package apps

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
	"golang.org/x/text/language"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

const (
	CatalogSchemaV2              = 2
	MaxCatalogV2ManifestBytes    = 256 << 10
	MaxCatalogV2IconBytes        = 512 << 10
	MaxCatalogV2OtherAssetBytes  = 2 << 20
	MaxCatalogV2EntryBytes       = 32 << 20
	MaxCatalogV2Locales          = 16
	MaxCatalogV2Screenshots      = 8
	MaxCatalogV2ImageDimension   = 4096
	MaxCatalogV2TranslationBytes = 256 << 10
	MaxCatalogV2MetadataBytes    = 256 << 10
	maxCatalogV2GzipOverhead     = 64 << 10
)

type catalogIndexEnvelope struct {
	SchemaVersion *int `json:"schema_version"`
}

type catalogV2StoreDoc struct {
	SchemaVersion int                   `json:"schema_version"`
	StoreID       string                `json:"store_id"`
	ReleaseID     string                `json:"release_id"`
	DefaultLocale string                `json:"default_locale"`
	Locales       []string              `json:"locales"`
	Entries       []catalogV2StoreEntry `json:"entries"`
}

type catalogV2StoreEntry struct {
	ID          string               `json:"id"`
	Version     string               `json:"version"`
	ContentHash string               `json:"content_hash"`
	Manifest    catalogV2ManifestRef `json:"manifest"`
}

type catalogV2ManifestRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type catalogV2ManifestDoc struct {
	SchemaVersion int                      `json:"schema_version"`
	ID            string                   `json:"id"`
	Version       string                   `json:"version"`
	Files         []catalogV2FileRef       `json:"files"`
	Compose       string                   `json:"compose"`
	Metadata      string                   `json:"metadata"`
	Translations  map[string]string        `json:"translations"`
	Assets        catalogV2AssetReferences `json:"assets"`
}

type catalogV2AssetReferences struct {
	Icon        string   `json:"icon"`
	Thumbnail   string   `json:"thumbnail,omitempty"`
	Screenshots []string `json:"screenshots,omitempty"`
}

type catalogV2FileRef struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	MediaType string `json:"media_type"`
}

type catalogV2MetadataDoc struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Params      []catalogParamDoc  `json:"params,omitempty"`
	Entry       *catalogEntryPtDoc `json:"entry,omitempty"`
}

type catalogV2TranslationDoc struct {
	Name              string            `json:"name,omitempty"`
	Description       string            `json:"description,omitempty"`
	ParamDescriptions map[string]string `json:"param_descriptions,omitempty"`
	ScreenshotAlt     []string          `json:"screenshot_alt,omitempty"`
}

type catalogV2FetchedFile struct {
	body []byte
	url  string
}

// parseCatalogIndex keeps the strict legacy v1 decoder intact and dispatches
// v2 only when the explicit schema_version discriminator is present.
func (c *Catalog) parseCatalogIndex(ctx context.Context, src CatalogSource, body []byte, localePreference string, indexResponseURL *url.URL) ([]CatalogEntry, error) {
	if !utf8.Valid(body) {
		return nil, errs.E(errs.CodeSchemaInvalid, "catalog index is not valid UTF-8", "uid", src.UID)
	}
	var envelope catalogIndexEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog index of source %q rejected: %v", src.Name, err), "uid", src.UID)
	}
	if envelope.SchemaVersion == nil {
		return c.parseCatalogV1(src, body)
	}
	if *envelope.SchemaVersion != CatalogSchemaV2 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog source %q uses unsupported schema_version %d", src.Name, *envelope.SchemaVersion), "uid", src.UID)
	}
	originURL, err := url.Parse(src.URL)
	if err != nil {
		return nil, catalogV2Invalid("source URL cannot be parsed")
	}
	if !catalogSameOrigin(originURL, indexResponseURL) {
		return nil, catalogV2Invalid("v2 store document was redirected outside the subscription origin")
	}
	entries, storeID, err := c.parseCatalogV2(ctx, src, body, localePreference, originURL, indexResponseURL)
	if err != nil {
		return nil, err
	}
	if err := c.bindCatalogStoreID(ctx, src.UID, storeID); err != nil {
		return nil, err
	}
	return entries, nil
}

func (c *Catalog) parseCatalogV1(src CatalogSource, body []byte) ([]CatalogEntry, error) {
	var doc catalogIndexDoc
	if err := jsonx.DecodeStrict(body, &doc); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog index of source %q rejected: %v", src.Name, err), "uid", src.UID)
	}
	entries := make([]CatalogEntry, 0, len(doc.Entries))
	seen := map[string]struct{}{}
	for _, d := range doc.Entries {
		e, err := d.validate()
		if err != nil {
			return nil, err
		}
		if _, dup := seen[e.ID]; dup {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog index declares entry %q twice", e.ID), "uid", src.UID)
		}
		seen[e.ID] = struct{}{}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, nil
}

func (c *Catalog) parseCatalogV2(ctx context.Context, src CatalogSource, body []byte, localePreference string, originURL, indexURL *url.URL) ([]CatalogEntry, string, error) {
	var store catalogV2StoreDoc
	if err := jsonx.DecodeStrict(body, &store); err != nil {
		return nil, "", catalogV2Invalid("store document rejected: %v", err)
	}
	if store.SchemaVersion != CatalogSchemaV2 {
		return nil, "", catalogV2Invalid("schema_version must be %d", CatalogSchemaV2)
	}
	if !entryIDRe.MatchString(store.StoreID) {
		return nil, "", catalogV2Invalid("store_id %q is outside the pinned slug grammar", store.StoreID)
	}
	if !entryIDRe.MatchString(store.ReleaseID) {
		return nil, "", catalogV2Invalid("release_id %q is outside the pinned slug grammar", store.ReleaseID)
	}
	if len(store.Locales) == 0 || len(store.Locales) > MaxCatalogV2Locales {
		return nil, "", catalogV2Invalid("locales count must be 1..%d", MaxCatalogV2Locales)
	}
	localeSet := make(map[string]struct{}, len(store.Locales))
	for _, locale := range store.Locales {
		if err := validateCatalogLocale(locale); err != nil {
			return nil, "", err
		}
		if _, exists := localeSet[locale]; exists {
			return nil, "", catalogV2Invalid("locales contains duplicate %q", locale)
		}
		localeSet[locale] = struct{}{}
	}
	if _, ok := localeSet[store.DefaultLocale]; !ok {
		return nil, "", catalogV2Invalid("default_locale %q is absent from locales", store.DefaultLocale)
	}
	if err := validateCatalogLocale(store.DefaultLocale); err != nil {
		return nil, "", err
	}
	if src.StoreID != "" && src.StoreID != store.StoreID {
		return nil, "", catalogStoreIdentityChanged(src.UID, src.StoreID, store.StoreID)
	}

	indexDir := path.Dir(indexURL.Path)
	releasePrefix := path.Join(indexDir, "releases", store.ReleaseID) + "/"
	requested := catalogLocalePreferences(localePreference)
	entries := make([]CatalogEntry, 0, len(store.Entries))
	seen := make(map[string]struct{}, len(store.Entries))
	for _, declared := range store.Entries {
		if _, exists := seen[declared.ID]; exists {
			return nil, "", catalogV2Invalid("store declares entry %q twice", declared.ID)
		}
		seen[declared.ID] = struct{}{}
		entry, err := c.fetchCatalogV2Entry(ctx, indexURL, originURL, releasePrefix, store, declared, localeSet, requested)
		if err != nil {
			return nil, "", err
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, store.StoreID, nil
}

func (c *Catalog) fetchCatalogV2Entry(ctx context.Context, indexURL, originURL *url.URL, releasePrefix string, store catalogV2StoreDoc, declared catalogV2StoreEntry, locales map[string]struct{}, requested []string) (CatalogEntry, error) {
	if !entryIDRe.MatchString(declared.ID) {
		return CatalogEntry{}, catalogV2Invalid("entry id %q is outside the pinned slug grammar", declared.ID)
	}
	if declared.Version == "" || len(declared.Version) > MaxEntryVersionBytes || strings.ContainsRune(declared.Version, 0) {
		return CatalogEntry{}, catalogV2Invalid("entry %q has an invalid version", declared.ID)
	}
	if err := validateCatalogDigest(declared.ContentHash); err != nil {
		return CatalogEntry{}, catalogV2Invalid("entry %q content_hash is invalid", declared.ID)
	}
	if declared.Manifest.Bytes <= 0 || declared.Manifest.Bytes > MaxCatalogV2ManifestBytes {
		return CatalogEntry{}, catalogV2TooLarge("entry %q manifest exceeds the %d-byte budget", declared.ID, MaxCatalogV2ManifestBytes)
	}
	if err := validateCatalogDigest(declared.Manifest.SHA256); err != nil || declared.Manifest.SHA256 != declared.ContentHash {
		return CatalogEntry{}, catalogV2Invalid("entry %q content_hash and manifest sha256 disagree", declared.ID)
	}
	expectedManifestPath := path.Join("releases", store.ReleaseID, "apps", declared.ID, "manifest.json")
	manifestPath, err := validateCatalogRelativePath(declared.Manifest.Path)
	if err != nil || manifestPath != expectedManifestPath {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest path is outside its declared release", declared.ID)
	}
	manifestURL, err := resolveCatalogPath(indexURL, manifestPath)
	if err != nil || !catalogURLWithin(indexURL, releasePrefix, manifestURL) {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest URL is outside its declared release", declared.ID)
	}
	manifestRaw, err := c.fetchCatalogV2Bytes(ctx, manifestURL, originURL, releasePrefix, MaxCatalogV2ManifestBytes)
	if err != nil {
		return CatalogEntry{}, err
	}
	if int64(len(manifestRaw)) != declared.Manifest.Bytes {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest byte count does not match", declared.ID)
	}
	manifestDigest := catalogSHA256(manifestRaw)
	if manifestDigest != declared.Manifest.SHA256 || manifestDigest != declared.ContentHash {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest content hash does not match", declared.ID)
	}
	if !utf8.Valid(manifestRaw) {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest is not valid UTF-8", declared.ID)
	}
	var manifest catalogV2ManifestDoc
	if err := jsonx.DecodeStrict(manifestRaw, &manifest); err != nil {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest rejected: %v", declared.ID, err)
	}
	if manifest.SchemaVersion != CatalogSchemaV2 || manifest.ID != declared.ID || manifest.Version != declared.Version {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest identity does not match the store snapshot", declared.ID)
	}
	if len(manifest.Assets.Screenshots) > MaxCatalogV2Screenshots {
		return CatalogEntry{}, catalogV2Invalid("entry %q has more than %d screenshots", declared.ID, MaxCatalogV2Screenshots)
	}
	if manifest.Compose != "compose.yaml" || manifest.Metadata != "meta.json" || manifest.Assets.Icon != "assets/icon.png" {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest omits a required asset or uses a noncanonical base path", declared.ID)
	}
	if manifest.Assets.Thumbnail != "" && manifest.Assets.Thumbnail != "assets/thumbnail.webp" {
		return CatalogEntry{}, catalogV2Invalid("entry %q thumbnail path is not canonical", declared.ID)
	}
	seenScreenshots := make(map[string]struct{}, len(manifest.Assets.Screenshots))
	for _, shot := range manifest.Assets.Screenshots {
		p, err := validateCatalogRelativePath(shot)
		if err != nil || !strings.HasPrefix(p, "assets/screenshots/") || path.Ext(p) == "" {
			return CatalogEntry{}, catalogV2Invalid("entry %q screenshot path is invalid", declared.ID)
		}
		if _, err := catalogV2ImageTypeForPath(p); err != nil {
			return CatalogEntry{}, catalogV2Invalid("entry %q screenshot path has an unsupported raster type", declared.ID)
		}
		if _, exists := seenScreenshots[p]; exists {
			return CatalogEntry{}, catalogV2Invalid("entry %q lists screenshot %q more than once", declared.ID, p)
		}
		seenScreenshots[p] = struct{}{}
	}
	for locale, p := range manifest.Translations {
		if _, ok := locales[locale]; !ok {
			return CatalogEntry{}, catalogV2Invalid("entry %q translation locale %q is undeclared", declared.ID, locale)
		}
		clean, err := validateCatalogRelativePath(p)
		if err != nil || clean != path.Join("i18n", locale+".json") {
			return CatalogEntry{}, catalogV2Invalid("entry %q translation path for %q is invalid", declared.ID, locale)
		}
	}
	manifestDir := path.Dir(manifestURL.Path)
	fileRefs, err := catalogV2ValidateFileRefs(manifest)
	if err != nil {
		return CatalogEntry{}, err
	}
	expectedPaths := map[string]string{
		manifest.Compose:     "compose",
		manifest.Metadata:    "metadata",
		manifest.Assets.Icon: "icon",
	}
	if manifest.Assets.Thumbnail != "" {
		expectedPaths[manifest.Assets.Thumbnail] = "thumbnail"
	}
	for locale, p := range manifest.Translations {
		expectedPaths[p] = "translation:" + locale
	}
	for i, p := range manifest.Assets.Screenshots {
		expectedPaths[p] = "screenshot:" + strconv.Itoa(i)
	}
	if len(expectedPaths) != len(fileRefs) {
		return CatalogEntry{}, catalogV2Invalid("entry %q manifest file list does not exactly cover its referenced content", declared.ID)
	}
	var total int64 = int64(len(manifestRaw))
	contents := make(map[string]catalogV2FetchedFile, len(fileRefs))
	for _, ref := range manifest.Files {
		role, ok := expectedPaths[ref.Path]
		if !ok {
			return CatalogEntry{}, catalogV2Invalid("entry %q manifest lists unreferenced file %q", declared.ID, ref.Path)
		}
		limit, err := catalogV2FileBudget(role, ref)
		if err != nil {
			return CatalogEntry{}, err
		}
		if ref.Bytes > MaxCatalogV2EntryBytes-total {
			return CatalogEntry{}, catalogV2TooLarge("entry %q content exceeds the %d-byte aggregate budget", declared.ID, MaxCatalogV2EntryBytes)
		}
		fileURL, err := resolveCatalogPath(manifestURL, ref.Path)
		if err != nil || !catalogURLWithin(indexURL, releasePrefix, fileURL) || !strings.HasPrefix(fileURL.Path, manifestDir+"/") {
			return CatalogEntry{}, catalogV2Invalid("entry %q file path %q escapes its release directory", declared.ID, ref.Path)
		}
		fileBody, err := c.fetchCatalogV2Bytes(ctx, fileURL, originURL, releasePrefix, limit)
		if err != nil {
			return CatalogEntry{}, err
		}
		if int64(len(fileBody)) != ref.Bytes {
			return CatalogEntry{}, catalogV2Invalid("entry %q file %q byte count does not match", declared.ID, ref.Path)
		}
		if catalogSHA256(fileBody) != ref.SHA256 {
			return CatalogEntry{}, catalogV2Invalid("entry %q file %q sha256 does not match", declared.ID, ref.Path)
		}
		if err := catalogV2ValidateFileContent(role, ref, fileBody); err != nil {
			return CatalogEntry{}, err
		}
		total += int64(len(fileBody))
		contents[ref.Path] = catalogV2FetchedFile{body: fileBody, url: fileURL.String()}
	}
	if total > MaxCatalogV2EntryBytes {
		return CatalogEntry{}, catalogV2TooLarge("entry %q content exceeds the %d-byte aggregate budget", declared.ID, MaxCatalogV2EntryBytes)
	}

	var metadata catalogV2MetadataDoc
	metadataRaw := contents[manifest.Metadata].body
	if !utf8.Valid(metadataRaw) {
		return CatalogEntry{}, catalogV2Invalid("entry %q metadata is not valid UTF-8", declared.ID)
	}
	if err := jsonx.DecodeStrict(metadataRaw, &metadata); err != nil {
		return CatalogEntry{}, catalogV2Invalid("entry %q metadata rejected: %v", declared.ID, err)
	}
	composeBytes := contents[manifest.Compose].body
	doc := catalogEntryDoc{
		ID: declared.ID, Name: metadata.Name, Description: metadata.Description,
		Version: declared.Version, Compose: string(composeBytes), Params: metadata.Params, Entry: metadata.Entry,
	}
	entry, err := doc.validate()
	if err != nil {
		return CatalogEntry{}, err
	}
	translations := make(map[string]catalogV2TranslationDoc, len(manifest.Translations))
	for locale, p := range manifest.Translations {
		raw := contents[p].body
		if !utf8.Valid(raw) {
			return CatalogEntry{}, catalogV2Invalid("entry %q translation %q is not valid UTF-8", declared.ID, locale)
		}
		var translated catalogV2TranslationDoc
		if err := jsonx.DecodeStrict(raw, &translated); err != nil {
			return CatalogEntry{}, catalogV2Invalid("entry %q translation %q rejected: %v", declared.ID, locale, err)
		}
		if err := validateCatalogV2Translation(entry, translated, len(manifest.Assets.Screenshots)); err != nil {
			return CatalogEntry{}, err
		}
		translations[locale] = translated
	}
	requestedLocale := catalogSelectLocale(requested, store.Locales, store.DefaultLocale, translations)
	applyCatalogV2Translation(&entry, translations[store.DefaultLocale])
	if requestedLocale != store.DefaultLocale {
		applyCatalogV2Translation(&entry, translations[requestedLocale])
	}
	entry.Icon = contents[manifest.Assets.Icon].url
	if manifest.Assets.Thumbnail != "" {
		entry.Thumbnail = contents[manifest.Assets.Thumbnail].url
	}
	for _, p := range manifest.Assets.Screenshots {
		entry.Screenshots = append(entry.Screenshots, CatalogScreenshot{URL: contents[p].url})
	}
	applyCatalogV2ScreenshotAlt(&entry, translations[store.DefaultLocale])
	if requestedLocale != store.DefaultLocale {
		applyCatalogV2ScreenshotAlt(&entry, translations[requestedLocale])
	}
	return entry, nil
}

func catalogV2ValidateFileRefs(manifest catalogV2ManifestDoc) (map[string]catalogV2FileRef, error) {
	if len(manifest.Files) == 0 {
		return nil, catalogV2Invalid("manifest files must not be empty")
	}
	refs := make(map[string]catalogV2FileRef, len(manifest.Files))
	previous := ""
	for i, ref := range manifest.Files {
		clean, err := validateCatalogRelativePath(ref.Path)
		if err != nil || clean != ref.Path {
			return nil, catalogV2Invalid("manifest file path %q is invalid", ref.Path)
		}
		if i > 0 && bytes.Compare([]byte(previous), []byte(ref.Path)) >= 0 {
			return nil, catalogV2Invalid("manifest files must be unique and sorted by UTF-8 path bytes")
		}
		previous = ref.Path
		if err := validateCatalogDigest(ref.SHA256); err != nil {
			return nil, catalogV2Invalid("manifest file %q sha256 is invalid", ref.Path)
		}
		if ref.Bytes <= 0 {
			return nil, catalogV2Invalid("manifest file %q must have a positive byte count", ref.Path)
		}
		refs[ref.Path] = ref
	}
	return refs, nil
}

func catalogV2FileBudget(role string, ref catalogV2FileRef) (int64, error) {
	var want string
	var max int64
	switch {
	case role == "compose":
		want, max = "application/yaml", MaxComposeBytes
	case role == "metadata" || strings.HasPrefix(role, "translation:"):
		want, max = "application/json", MaxCatalogV2MetadataBytes
		if strings.HasPrefix(role, "translation:") {
			max = MaxCatalogV2TranslationBytes
		}
	case role == "icon":
		want, max = "image/png", MaxCatalogV2IconBytes
	case role == "thumbnail":
		want, max = "image/webp", MaxCatalogV2OtherAssetBytes
	case strings.HasPrefix(role, "screenshot:"):
		want = catalogV2ImageMediaType(ref.Path)
		max = MaxCatalogV2OtherAssetBytes
	default:
		return 0, catalogV2Invalid("manifest contains an unknown content role")
	}
	if want == "" || ref.MediaType != want {
		return 0, catalogV2Invalid("file %q media_type %q does not match its allowed type", ref.Path, ref.MediaType)
	}
	if ref.Bytes > max {
		return 0, catalogV2TooLarge("file %q exceeds the %d-byte budget", ref.Path, max)
	}
	return max, nil
}

func catalogV2ImageTypeForPath(filePath string) (string, error) {
	switch strings.ToLower(path.Ext(filePath)) {
	case ".png":
		return "image/png", nil
	case ".jpg", ".jpeg":
		return "image/jpeg", nil
	case ".webp":
		return "image/webp", nil
	case ".gif":
		return "image/gif", nil
	default:
		return "", errors.New("unsupported raster extension")
	}
}

func catalogV2ImageMediaType(filePath string) string {
	mediaType, _ := catalogV2ImageTypeForPath(filePath)
	return mediaType
}

func catalogV2ValidateFileContent(role string, ref catalogV2FileRef, body []byte) error {
	switch {
	case role == "compose":
		if strings.ContainsRune(string(body), 0) {
			return catalogV2Invalid("compose declaration contains NUL")
		}
	case role == "metadata" || strings.HasPrefix(role, "translation:"):
		if !utf8.Valid(body) {
			return catalogV2Invalid("JSON content %q is not valid UTF-8", ref.Path)
		}
	case role == "icon" || role == "thumbnail" || strings.HasPrefix(role, "screenshot:"):
		cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
		if err != nil {
			return catalogV2Invalid("raster asset %q cannot be decoded", ref.Path)
		}
		wantFormat := map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/webp": "webp", "image/gif": "gif"}[ref.MediaType]
		if wantFormat == "" || format != wantFormat {
			return catalogV2Invalid("raster asset %q bytes do not match media_type %q", ref.Path, ref.MediaType)
		}
		if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxCatalogV2ImageDimension || cfg.Height > MaxCatalogV2ImageDimension {
			return catalogV2Invalid("raster asset %q dimensions exceed %d×%d", ref.Path, MaxCatalogV2ImageDimension, MaxCatalogV2ImageDimension)
		}
	}
	return nil
}

func validateCatalogV2Translation(entry CatalogEntry, translation catalogV2TranslationDoc, screenshotCount int) error {
	if (translation.Name != "" && strings.TrimSpace(translation.Name) == "") ||
		len(translation.Name) > MaxEntryNameBytes || len(translation.Description) > MaxEntryDescriptionBytes ||
		strings.ContainsAny(translation.Name+translation.Description, "\x00\r\n") {
		return catalogV2Invalid("entry %q translation text is outside its byte or character budget", entry.ID)
	}
	params := make(map[string]struct{}, len(entry.Params))
	for _, p := range entry.Params {
		params[p.Name] = struct{}{}
	}
	for name, description := range translation.ParamDescriptions {
		if _, ok := params[name]; !ok {
			return catalogV2Invalid("entry %q translation refers to undeclared parameter %q", entry.ID, name)
		}
		if len(description) > MaxEntryDescriptionBytes || strings.ContainsRune(description, 0) {
			return catalogV2Invalid("entry %q parameter translation exceeds its byte budget", entry.ID)
		}
	}
	if translation.ScreenshotAlt != nil && len(translation.ScreenshotAlt) != screenshotCount {
		return catalogV2Invalid("entry %q screenshot_alt count does not match the ordered screenshots", entry.ID)
	}
	for _, alt := range translation.ScreenshotAlt {
		if len(alt) > MaxEntryDescriptionBytes || strings.ContainsRune(alt, 0) {
			return catalogV2Invalid("entry %q screenshot alt exceeds its byte budget", entry.ID)
		}
	}
	return nil
}

func applyCatalogV2Translation(entry *CatalogEntry, translation catalogV2TranslationDoc) {
	if translation.Name != "" {
		entry.Name = strings.TrimSpace(translation.Name)
	}
	if translation.Description != "" {
		entry.Description = translation.Description
	}
	for i := range entry.Params {
		if translated, ok := translation.ParamDescriptions[entry.Params[i].Name]; ok {
			entry.Params[i].Description = translated
		}
	}
}

func applyCatalogV2ScreenshotAlt(entry *CatalogEntry, translation catalogV2TranslationDoc) {
	if translation.ScreenshotAlt == nil {
		return
	}
	for i := range entry.Screenshots {
		entry.Screenshots[i].Alt = translation.ScreenshotAlt[i]
	}
}

func catalogSelectLocale(preferences, locales []string, defaultLocale string, translations map[string]catalogV2TranslationDoc) string {
	available := make(map[string]struct{}, len(locales))
	for _, locale := range locales {
		available[locale] = struct{}{}
	}
	for _, preference := range preferences {
		if _, supported := available[preference]; !supported {
			continue
		}
		if _, translated := translations[preference]; translated {
			return preference
		}
	}
	return defaultLocale
}

func catalogLocalePreferences(header string) []string {
	type preference struct {
		locale string
		q      float64
		order  int
	}
	var prefs []preference
	for order, item := range strings.Split(header, ",") {
		parts := strings.Split(strings.TrimSpace(item), ";")
		locale := strings.TrimSpace(parts[0])
		if locale == "" || locale == "*" {
			continue
		}
		quality := 1.0
		valid := true
		for _, param := range parts[1:] {
			key, value, found := strings.Cut(strings.TrimSpace(param), "=")
			if found && strings.TrimSpace(key) == "q" {
				parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				if err != nil || parsed <= 0 || parsed > 1 {
					valid = false
					break
				}
				quality = parsed
			}
		}
		if valid && quality > 0 {
			prefs = append(prefs, preference{locale: locale, q: quality, order: order})
		}
	}
	sort.SliceStable(prefs, func(i, j int) bool {
		if prefs[i].q != prefs[j].q {
			return prefs[i].q > prefs[j].q
		}
		return prefs[i].order < prefs[j].order
	})
	out := make([]string, 0, len(prefs))
	for _, pref := range prefs {
		out = append(out, pref.locale)
	}
	return out
}

func validateCatalogLocale(raw string) error {
	if raw == "" || len(raw) > 64 {
		return catalogV2Invalid("locale %q is outside the exact locale tag budget", raw)
	}
	tag, err := language.Parse(raw)
	if err != nil || tag.String() != raw {
		return catalogV2Invalid("locale %q is not a canonical exact locale tag", raw)
	}
	return nil
}

func validateCatalogRelativePath(raw string) (string, error) {
	if raw == "" || strings.ContainsAny(raw, "\\\x00?#") {
		return "", catalogV2Invalid("path %q is not a relative URL path", raw)
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasPrefix(u.Path, "/") {
		return "", catalogV2Invalid("path %q is not a relative URL path", raw)
	}
	if !utf8.ValidString(u.Path) || u.Path == "" || path.Clean(u.Path) != u.Path {
		return "", catalogV2Invalid("path %q is not normalized", raw)
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.Contains(segment, ":") || strings.Contains(segment, "\\") {
			return "", catalogV2Invalid("path %q contains a forbidden segment", raw)
		}
	}
	if strings.Contains(strings.ToLower(u.RawPath), "%2f") || strings.Contains(strings.ToLower(u.RawPath), "%5c") {
		return "", catalogV2Invalid("path %q contains an encoded path separator", raw)
	}
	return u.Path, nil
}

func resolveCatalogPath(base *url.URL, relative string) (*url.URL, error) {
	clean, err := validateCatalogRelativePath(relative)
	if err != nil {
		return nil, err
	}
	resolved := base.ResolveReference(&url.URL{Path: clean})
	if resolved.Scheme != "https" || resolved.User != nil || resolved.RawQuery != "" || resolved.Fragment != "" {
		return nil, catalogV2Invalid("resolved path is outside the HTTPS catalog boundary")
	}
	if len(resolved.String()) > MaxEntryIconBytes {
		return nil, catalogV2TooLarge("resolved asset URL exceeds the %d-byte budget", MaxEntryIconBytes)
	}
	return resolved, nil
}

func catalogURLWithin(origin *url.URL, prefix string, candidate *url.URL) bool {
	return candidate != nil && origin != nil && catalogSameOrigin(origin, candidate) &&
		candidate.User == nil && candidate.RawQuery == "" && candidate.Fragment == "" && strings.HasPrefix(candidate.Path, prefix)
}

func catalogSameOrigin(a, b *url.URL) bool {
	return a != nil && b != nil && strings.EqualFold(a.Scheme, "https") && strings.EqualFold(b.Scheme, "https") &&
		strings.EqualFold(a.Hostname(), b.Hostname()) && catalogEffectivePort(a) == catalogEffectivePort(b)
}

func catalogEffectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return ""
}

func (c *Catalog) fetchCatalogV2Bytes(ctx context.Context, target, origin *url.URL, releasePrefix string, limit int64) ([]byte, error) {
	if !catalogURLWithin(origin, releasePrefix, target) {
		return nil, catalogV2Invalid("resource URL is outside the declared release")
	}
	client := *c.client
	priorCheck := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || !catalogURLWithin(origin, releasePrefix, req.URL) {
			return catalogV2Invalid("resource redirect leaves the declared release")
		}
		if priorCheck != nil {
			return priorCheck(req, via)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, catalogV2Invalid("resource URL is not requestable")
	}
	resp, err := client.Do(req)
	if err != nil {
		var schemaErr *errs.Error
		if errors.As(err, &schemaErr) && schemaErr.Code == errs.CodeSchemaInvalid {
			return nil, schemaErr
		}
		return nil, errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("catalog v2 resource request failed: %v", err))
	}
	defer func() { _ = resp.Body.Close() }()
	if !catalogURLWithin(origin, releasePrefix, resp.Request.URL) {
		return nil, catalogV2Invalid("resource response came from outside the declared release")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("catalog v2 resource answered HTTP %d", resp.StatusCode), "status", strconv.Itoa(resp.StatusCode))
	}
	body, tooLarge, readErr := readCatalogHTTPBody(resp, limit)
	if readErr != nil {
		return nil, errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("catalog v2 resource body unreadable: %v", readErr))
	}
	if tooLarge {
		return nil, catalogV2TooLarge("catalog v2 resource exceeds the %d-byte budget", limit)
	}
	return body, nil
}

func readCatalogHTTPBody(resp *http.Response, limit int64) ([]byte, bool, error) {
	reader := io.Reader(resp.Body)
	if !resp.Uncompressed {
		encoding := strings.TrimSpace(strings.ToLower(resp.Header.Get("Content-Encoding")))
		if encoding != "" && encoding != "identity" {
			if encoding != "gzip" {
				return nil, false, fmt.Errorf("unsupported content encoding %q", encoding)
			}
			compressed, err := io.ReadAll(io.LimitReader(resp.Body, limit+maxCatalogV2GzipOverhead+1))
			if err != nil {
				return nil, false, fmt.Errorf("compressed body unreadable: %w", err)
			}
			if int64(len(compressed)) > limit+maxCatalogV2GzipOverhead {
				return nil, true, nil
			}
			gz, err := gzip.NewReader(bytes.NewReader(compressed))
			if err != nil {
				return nil, false, fmt.Errorf("compressed body is invalid: %w", err)
			}
			defer func() { _ = gz.Close() }()
			reader = gz
		}
	}
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) > limit {
		return nil, true, nil
	}
	return body, false, nil
}

func (c *Catalog) bindCatalogStoreID(ctx context.Context, sourceUID, storeID string) error {
	return c.svc.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(sqlite.ReadOnly{Querier: tx})
		row, err := q.GetAppCatalogSourceByID(ctx, sourceUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "no such catalog source", "uid", sourceUID)
		}
		if err != nil {
			return fmt.Errorf("apps: read catalog store identity: %w", err)
		}
		if row.StoreID != "" {
			if row.StoreID != storeID {
				return catalogStoreIdentityChanged(sourceUID, row.StoreID, storeID)
			}
			return nil
		}
		n, err := opdb.New(tx).BindAppCatalogStoreID(ctx, opdb.BindAppCatalogStoreIDParams{ID: sourceUID, StoreID: storeID})
		if err != nil {
			return fmt.Errorf("apps: bind catalog store identity: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: bind catalog store identity affected %d rows, want 1", n))
			}
			row, err = q.GetAppCatalogSourceByID(ctx, sourceUID)
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound, "no such catalog source", "uid", sourceUID)
			}
			if err != nil {
				return errsInternal(fmt.Sprintf("apps: catalog store identity read-back after zero-row update failed: %v", err))
			}
			return replayBindOutcome(sourceUID, row.StoreID, storeID)
		}
		row, err = q.GetAppCatalogSourceByID(ctx, sourceUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "no such catalog source", "uid", sourceUID)
		}
		if err != nil {
			return errsInternal(fmt.Sprintf("apps: catalog store identity read-back failed: %v", err))
		}
		if row.StoreID != storeID {
			return errs.E(errs.CodeObservationStale,
				fmt.Sprintf("catalog source %s store_id changed while being bound; retry catalog validation", sourceUID), "uid", sourceUID)
		}
		return nil
	})
}

// replayBindOutcome classifies the read-back after a zero-row
// BindAppCatalogStoreID (RowsAffected 两段式:n==0 不是成功,必须复读分类)。
// 并发方已绑同值 = 目标状态已达成(nil);复读为不同值 = 订阅身份变更,
// 需退订重订;复读仍为空 = 观察失效,重走校验(naslo-96u4)。
func replayBindOutcome(sourceUID, replayedStoreID, storeID string) error {
	switch {
	case replayedStoreID == storeID && replayedStoreID != "":
		// 并发 bind 落的就是同一值:目标状态已达成,不是冲突。
		return nil
	case replayedStoreID != "":
		return catalogStoreIdentityChanged(sourceUID, replayedStoreID, storeID)
	}
	return errs.E(errs.CodeObservationStale,
		"catalog source changed while store identity was being bound; retry catalog validation", "uid", sourceUID)
}

func catalogStoreIdentityChanged(sourceUID, previous, current string) error {
	return errs.E(errs.CodeObservationStale,
		fmt.Sprintf("catalog source %s changed store_id from %q to %q; remove and re-add the source to subscribe to a different store", sourceUID, previous, current),
		"uid", sourceUID)
}

func validateCatalogDigest(raw string) error {
	if len(raw) != sha256.Size*2 {
		return errors.New("sha256 must be 64 lowercase hexadecimal characters")
	}
	decoded, err := hex.DecodeString(raw)
	if err != nil || hex.EncodeToString(decoded) != raw {
		return errors.New("sha256 must be 64 lowercase hexadecimal characters")
	}
	return nil
}

func catalogSHA256(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func catalogV2Invalid(format string, args ...any) error {
	return errs.E(errs.CodeSchemaInvalid, "catalog v2: "+fmt.Sprintf(format, args...))
}

func catalogV2TooLarge(format string, args ...any) error {
	return errs.E(errs.CodePayloadTooLarge, "catalog v2: "+fmt.Sprintf(format, args...))
}
