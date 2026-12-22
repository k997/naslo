package apps

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
)

type catalogV2TestFixture struct {
	store       catalogV2StoreDoc
	manifest    catalogV2ManifestDoc
	files       map[string][]byte
	manifestRaw []byte
	storeRaw    []byte
	paths       map[string][]byte
	redirect    string
	gzipAssets  bool
	outsideHits atomic.Int32
}

func newCatalogV2TestFixture(t *testing.T, screenshotWidth int) *catalogV2TestFixture {
	t.Helper()
	compose := []byte("services:\r\n  demo:\r\n    image: alpine:latest\r\n")
	metadata, err := json.Marshal(catalogV2MetadataDoc{
		Name:        "Default Application",
		Description: "English description",
		Params:      []catalogParamDoc{{Name: "PORT", Default: "8080", Description: "Host port", Required: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	en, err := json.Marshal(catalogV2TranslationDoc{
		Name: "Default Application EN", Description: "English override",
		ParamDescriptions: map[string]string{"PORT": "English port"},
		ScreenshotAlt:     []string{"English screenshot"},
	})
	if err != nil {
		t.Fatal(err)
	}
	zh, err := json.Marshal(catalogV2TranslationDoc{
		Name: "应用 zh-CN", Description: "中文描述",
		ParamDescriptions: map[string]string{"PORT": "主机端口"},
		ScreenshotAlt:     []string{"中文截图"},
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture := &catalogV2TestFixture{
		store: catalogV2StoreDoc{
			SchemaVersion: CatalogSchemaV2,
			StoreID:       "naslo-test-store",
			ReleaseID:     "release-20261014",
			DefaultLocale: "en",
			Locales:       []string{"en", "zh-CN"},
		},
		manifest: catalogV2ManifestDoc{
			SchemaVersion: CatalogSchemaV2,
			ID:            "demo-app",
			Version:       "1.2.3",
			Compose:       "compose.yaml",
			Metadata:      "meta.json",
			Translations: map[string]string{
				"en":    "i18n/en.json",
				"zh-CN": "i18n/zh-CN.json",
			},
			Assets: catalogV2AssetReferences{
				Icon:        "assets/icon.png",
				Screenshots: []string{"assets/screenshots/01.png"},
			},
		},
		files: map[string][]byte{
			"compose.yaml":              compose,
			"meta.json":                 metadata,
			"i18n/en.json":              en,
			"i18n/zh-CN.json":           zh,
			"assets/icon.png":           catalogV2TestPNG(t, 1, 1),
			"assets/screenshots/01.png": catalogV2TestPNG(t, screenshotWidth, 1),
		},
		paths: make(map[string][]byte),
	}
	fixture.rebuild()
	return fixture
}

func (f *catalogV2TestFixture) rebuild() {
	paths := make([]string, 0, len(f.files))
	for p := range f.files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	f.manifest.Files = make([]catalogV2FileRef, 0, len(paths))
	for _, p := range paths {
		body := f.files[p]
		mediaType := "application/json"
		switch p {
		case "compose.yaml":
			mediaType = "application/yaml"
		case "assets/icon.png", "assets/screenshots/01.png":
			mediaType = "image/png"
		}
		f.manifest.Files = append(f.manifest.Files, catalogV2FileRef{
			Path: p, SHA256: catalogSHA256(body), Bytes: int64(len(body)), MediaType: mediaType,
		})
	}
	f.repackManifest()
}

func (f *catalogV2TestFixture) repackManifest() {
	manifestRaw, err := json.Marshal(f.manifest)
	if err != nil {
		panic(err)
	}
	f.manifestRaw = manifestRaw
	if len(f.store.Entries) == 0 {
		f.store.Entries = []catalogV2StoreEntry{{ID: f.manifest.ID, Version: f.manifest.Version}}
	}
	entry := &f.store.Entries[0]
	entry.ID = f.manifest.ID
	entry.Version = f.manifest.Version
	entry.ContentHash = catalogSHA256(manifestRaw)
	if entry.Manifest.Path == "" {
		entry.Manifest.Path = path.Join("releases", f.store.ReleaseID, "apps", f.manifest.ID, "manifest.json")
	}
	entry.Manifest.SHA256 = entry.ContentHash
	entry.Manifest.Bytes = int64(len(manifestRaw))
	f.repackStore()
}

func (f *catalogV2TestFixture) repackStore() {
	storeRaw, err := json.Marshal(f.store)
	if err != nil {
		panic(err)
	}
	f.storeRaw = storeRaw
	f.paths = map[string][]byte{"/dist/store.json": storeRaw}
	if len(f.store.Entries) == 0 {
		return
	}
	manifestPath := path.Join("/dist", f.store.Entries[0].Manifest.Path)
	f.paths[manifestPath] = f.manifestRaw
	for p, body := range f.files {
		f.paths[path.Join(path.Dir(manifestPath), p)] = body
	}
}

func catalogV2TestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for x := 0; x < width; x++ {
		img.Set(x, 0, color.NRGBA{R: uint8(x), G: 42, B: 99, A: 255})
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return out.Bytes()
}

func openCatalogV2TestSource(t *testing.T, f *catalogV2TestFixture) (*Catalog, CatalogSource, *httptest.Server) {
	t.Helper()
	f.repackStore()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == f.redirect {
			http.Redirect(w, r, "/outside.png", http.StatusFound)
			return
		}
		if r.URL.Path == "/outside.png" {
			f.outsideHits.Add(1)
		}
		body, ok := f.paths[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if f.gzipAssets {
			w.Header().Set("Content-Encoding", "gzip")
			writer := gzip.NewWriter(w)
			if _, err := writer.Write(body); err != nil {
				t.Errorf("gzip response body: %v", err)
				return
			}
			if err := writer.Close(); err != nil {
				t.Errorf("close gzip response: %v", err)
			}
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	h := newHarness(t)
	client := srv.Client()
	if f.gzipAssets {
		transport := client.Transport.(*http.Transport).Clone()
		transport.DisableCompression = true
		client.Transport = transport
	}
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: client})
	if err != nil {
		t.Fatalf("new catalog: %v", err)
	}
	source := mustAddSource(t, c, "v2 feed", srv.URL+"/dist/store.json", OriginUser)
	return c, source, srv
}

func TestCatalogV2GzipResourcesAreDecodedWithinBudget(t *testing.T) {
	f := newCatalogV2TestFixture(t, 1)
	f.gzipAssets = true
	c, source, _ := openCatalogV2TestSource(t, f)
	entries, err := c.FetchIndex(context.Background(), source.UID)
	if err != nil {
		t.Fatalf("fetch gzip encoded v2 resources: %v", err)
	}
	if len(entries) != 1 || entries[0].Compose != string(f.files["compose.yaml"]) {
		t.Fatalf("gzip resource result = %+v", entries)
	}
}

func TestCatalogV2TranslationsAssetsAndComposeBytes(t *testing.T) {
	f := newCatalogV2TestFixture(t, 1)
	c, source, srv := openCatalogV2TestSource(t, f)

	entries, err := c.FetchIndexLocale(context.Background(), source.UID, "zh-CN;q=0.7, en;q=0.9")
	if err != nil {
		t.Fatalf("fetch localized v2 index: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want one", len(entries))
	}
	entry := entries[0]
	if entry.ID != "demo-app" || entry.Version != "1.2.3" || entry.Name != "Default Application EN" {
		t.Fatalf("weighted exact locale selection = %+v", entry)
	}
	if entry.Description != "English override" || len(entry.Params) != 1 || entry.Params[0].Description != "English port" {
		t.Fatalf("localized metadata = %+v", entry)
	}
	if len(entry.Screenshots) != 1 || entry.Screenshots[0].Alt != "English screenshot" {
		t.Fatalf("localized screenshot alt = %+v", entry.Screenshots)
	}
	if entry.Icon != srv.URL+"/dist/releases/release-20261014/apps/demo-app/assets/icon.png" ||
		entry.Screenshots[0].URL != srv.URL+"/dist/releases/release-20261014/apps/demo-app/assets/screenshots/01.png" {
		t.Fatalf("verified asset URLs = icon %q screenshots %+v", entry.Icon, entry.Screenshots)
	}
	if entry.Compose != string(f.files["compose.yaml"]) {
		t.Fatalf("compose bytes changed: got %q, want %q", entry.Compose, f.files["compose.yaml"])
	}

	entries, err = c.FetchIndexLocale(context.Background(), source.UID, "zh-CN, en;q=0.5")
	if err != nil {
		t.Fatalf("fetch Chinese locale: %v", err)
	}
	if entries[0].Name != "应用 zh-CN" || entries[0].Params[0].Description != "主机端口" || entries[0].Screenshots[0].Alt != "中文截图" {
		t.Fatalf("exact zh-CN translation not selected: %+v", entries[0])
	}
	entries, err = c.FetchIndexLocale(context.Background(), source.UID, "fr-FR, zh;q=0.5")
	if err != nil {
		t.Fatalf("fetch fallback locale: %v", err)
	}
	if entries[0].Name != "Default Application EN" {
		t.Fatalf("unsupported or inexact locale did not fall back to default: %q", entries[0].Name)
	}
	stored, err := c.getSource(context.Background(), source.UID)
	if err != nil || stored.StoreID != f.store.StoreID {
		t.Fatalf("store identity read-back = %q, err %v", stored.StoreID, err)
	}
}

func TestCatalogV2StoreIDChangeRequiresResubscription(t *testing.T) {
	f := newCatalogV2TestFixture(t, 1)
	c, source, _ := openCatalogV2TestSource(t, f)
	if _, err := c.FetchIndex(context.Background(), source.UID); err != nil {
		t.Fatalf("initial v2 fetch: %v", err)
	}
	f.store.StoreID = "replacement-store"
	f.repackStore()
	_, err := c.FetchIndex(context.Background(), source.UID)
	wantCode(t, err, errs.CodeObservationStale)
	stored, err := c.getSource(context.Background(), source.UID)
	if err != nil || stored.StoreID != "naslo-test-store" {
		t.Fatalf("changed store identity overwrote the original binding: %+v, err %v", stored, err)
	}
	if err := c.RemoveSource(context.Background(), source.UID); err != nil {
		t.Fatalf("remove old subscription: %v", err)
	}
	readded := mustAddSource(t, c, "v2 feed readded", source.URL, OriginUser)
	if readded.UID == source.UID {
		t.Fatal("re-subscription reused the previous source identity")
	}
	if _, err := c.FetchIndex(context.Background(), readded.UID); err != nil {
		t.Fatalf("new subscription did not accept new store identity: %v", err)
	}
}

// TestCatalogV2BindReplayClassifiesConcurrentSameValueBindAsAchieved 钉
// naslo-96u4:零行 bind 的复读分类。生产装配(单写连接 + BEGIN IMMEDIATE)
// 把真实写者完全串行化,n==0 复读同值的交错无法由外部并发确定性触达——
// 测试面直接在分类缝(replayBindOutcome)上钉;另以真库并发 bind 钉顶层
// 同值分支与整体「均成功」语义。
func TestCatalogV2BindReplayClassifiesConcurrentSameValueBindAsAchieved(t *testing.T) {
	t.Run("zero-row replay with the same store id is the achieved target, not a conflict", func(t *testing.T) {
		if err := replayBindOutcome("src-test", "naslo-test-store", "naslo-test-store"); err != nil {
			t.Fatalf("concurrent same-value bind must settle as achieved: %v (want nil)", err)
		}
	})
	t.Run("zero-row replay with a different store id still requires resubscription", func(t *testing.T) {
		err := replayBindOutcome("src-test", "replacement-store", "naslo-test-store")
		wantCode(t, err, errs.CodeObservationStale)
		var detail bool
		for _, d := range strings.SplitN(err.Error(), "\n", 2) {
			detail = detail || strings.Contains(d, "changed store_id")
		}
		if !detail {
			t.Fatalf("err = %v, want the identity-change wording", err)
		}
	})
	t.Run("zero-row replay reading an empty store id stays observation-stale", func(t *testing.T) {
		err := replayBindOutcome("src-test", "", "naslo-test-store")
		wantCode(t, err, errs.CodeObservationStale)
	})
	t.Run("concurrent same-value binds against a real database all succeed", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, 1)
		c, source, _ := openCatalogV2TestSource(t, f)
		if _, err := c.FetchIndex(context.Background(), source.UID); err != nil {
			t.Fatalf("initial v2 fetch: %v", err)
		}
		const binders = 8
		var wg sync.WaitGroup
		errsOut := make([]error, binders)
		for i := 0; i < binders; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				errsOut[i] = c.bindCatalogStoreID(context.Background(), source.UID, f.store.StoreID)
			}(i)
		}
		wg.Wait()
		for i, err := range errsOut {
			if err != nil {
				t.Fatalf("concurrent binder %d: %v (same-value bind must never report OBSERVATION_STALE)", i, err)
			}
		}
		stored, err := c.getSource(context.Background(), source.UID)
		if err != nil || stored.StoreID != f.store.StoreID {
			t.Fatalf("stored identity = %q, err %v", stored.StoreID, err)
		}
	})
}

func TestCatalogV2LocaleInstallReplayPreservesLocalizedSnapshot(t *testing.T) {
	f := newCatalogV2TestFixture(t, 1)
	c, source, _ := openCatalogV2TestSource(t, f)
	spec := CatalogInstallSpec{
		SourceUID: source.UID, EntryID: "demo-app", IdempotencyKey: "v2-localized-install",
		LocalePreference: "zh-CN", Params: map[string]string{"PORT": "18234"},
	}
	first, err := c.InstallFromCatalog(context.Background(), spec)
	if err != nil {
		t.Fatalf("install localized entry: %v", err)
	}
	if first.App.Name != "应用 zh-CN" || first.Entry.Name != "应用 zh-CN" || first.Entry.Screenshots[0].Alt != "中文截图" {
		t.Fatalf("localized install result = %+v", first)
	}
	replay, err := c.InstallFromCatalog(context.Background(), spec)
	if err != nil {
		t.Fatalf("replay localized install: %v", err)
	}
	if replay.App.UID != first.App.UID || replay.Entry.Name != first.Entry.Name ||
		len(replay.Entry.Screenshots) != 1 || replay.Entry.Screenshots[0] != first.Entry.Screenshots[0] {
		t.Fatalf("localized ledger replay differs: first %+v replay %+v", first.Entry, replay.Entry)
	}
	spec.LocalePreference = "en"
	_, err = c.InstallFromCatalog(context.Background(), spec)
	wantCode(t, err, errs.CodeIdempotencyKeyReused)
}

func TestCatalogV2RejectsTamperingAndReleaseEscapes(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*catalogV2TestFixture)
	}{
		{
			name: "tampered raster bytes",
			mutate: func(f *catalogV2TestFixture) {
				f.files["assets/icon.png"][len(f.files["assets/icon.png"])-1] ^= 0xff
			},
		},
		{
			name: "manifest traversal",
			mutate: func(f *catalogV2TestFixture) {
				f.store.Entries[0].Manifest.Path = "../releases/release-20261014/apps/demo-app/manifest.json"
				f.repackStore()
			},
		},
		{
			name: "mixed release",
			mutate: func(f *catalogV2TestFixture) {
				f.store.ReleaseID = "replacement-release"
				f.repackStore()
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCatalogV2TestFixture(t, 1)
			tc.mutate(f)
			c, source, _ := openCatalogV2TestSource(t, f)
			_, err := c.FetchIndex(context.Background(), source.UID)
			wantCode(t, err, errs.CodeSchemaInvalid)
		})
	}

	t.Run("redirect outside release prefix", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, 1)
		f.redirect = "/dist/releases/release-20261014/apps/demo-app/assets/icon.png"
		c, source, _ := openCatalogV2TestSource(t, f)
		_, err := c.FetchIndex(context.Background(), source.UID)
		wantCode(t, err, errs.CodeSchemaInvalid)
		if f.outsideHits.Load() != 0 {
			t.Fatalf("followed redirect outside release prefix %d times", f.outsideHits.Load())
		}
	})
}

func TestCatalogV2BudgetsAndRasterDimensions(t *testing.T) {
	t.Run("too many locales", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, 1)
		f.store.Locales = []string{"en", "zh-CN", "fr", "de", "es", "it", "ja", "ko", "pt", "ru", "ar", "hi", "nl", "sv", "pl", "tr", "uk"}
		f.repackStore()
		c, source, _ := openCatalogV2TestSource(t, f)
		_, err := c.FetchIndex(context.Background(), source.UID)
		wantCode(t, err, errs.CodeSchemaInvalid)
	})

	t.Run("manifest budget", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, 1)
		f.store.Entries[0].Manifest.Bytes = MaxCatalogV2ManifestBytes + 1
		f.repackStore()
		c, source, _ := openCatalogV2TestSource(t, f)
		_, err := c.FetchIndex(context.Background(), source.UID)
		wantCode(t, err, errs.CodePayloadTooLarge)
	})

	t.Run("icon budget", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, 1)
		for i := range f.manifest.Files {
			if f.manifest.Files[i].Path == "assets/icon.png" {
				f.manifest.Files[i].Bytes = MaxCatalogV2IconBytes + 1
			}
		}
		f.repackManifest()
		c, source, _ := openCatalogV2TestSource(t, f)
		_, err := c.FetchIndex(context.Background(), source.UID)
		wantCode(t, err, errs.CodePayloadTooLarge)
	})

	t.Run("screenshot count", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, 1)
		f.manifest.Assets.Screenshots = []string{
			"assets/screenshots/01.png", "assets/screenshots/02.png", "assets/screenshots/03.png",
			"assets/screenshots/04.png", "assets/screenshots/05.png", "assets/screenshots/06.png",
			"assets/screenshots/07.png", "assets/screenshots/08.png", "assets/screenshots/09.png",
		}
		f.repackManifest()
		c, source, _ := openCatalogV2TestSource(t, f)
		_, err := c.FetchIndex(context.Background(), source.UID)
		wantCode(t, err, errs.CodeSchemaInvalid)
	})

	t.Run("image dimensions", func(t *testing.T) {
		f := newCatalogV2TestFixture(t, MaxCatalogV2ImageDimension+1)
		c, source, _ := openCatalogV2TestSource(t, f)
		_, err := c.FetchIndex(context.Background(), source.UID)
		wantCode(t, err, errs.CodeSchemaInvalid)
	})
}

func TestCatalogV2UnknownSchemaVersionRefused(t *testing.T) {
	h := newHarness(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"schema_version":3,"store_id":"a","release_id":"b","default_locale":"en","locales":["en"],"entries":[]}`))
	}))
	t.Cleanup(srv.Close)
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	source := mustAddSource(t, c, "future feed", srv.URL, OriginUser)
	_, err = c.FetchIndex(context.Background(), source.UID)
	wantCode(t, err, errs.CodeSchemaInvalid)
}

func TestCatalogV2RelativePathGrammar(t *testing.T) {
	for _, p := range []string{"/absolute", "../escape", "assets/../../escape", `assets\\icon.png`, "https://evil.example/a", "assets/icon.png?token=x", "assets/%2e%2e/escape"} {
		t.Run(strings.ReplaceAll(p, "/", "_"), func(t *testing.T) {
			if _, err := validateCatalogRelativePath(p); err == nil {
				t.Fatalf("accepted unsafe path %q", p)
			}
		})
	}
	if _, err := validateCatalogRelativePath("assets/icon.png"); err != nil {
		t.Fatalf("rejected valid relative asset path: %v", err)
	}
}
