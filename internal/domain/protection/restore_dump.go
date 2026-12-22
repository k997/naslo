package protection

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"sort"
	"strings"

	"naslo/internal/errs"
)

const tarBlockSize = 512

// extractManifestDump consumes restic's stdout-only dump face. Complete
// coverage is one directory dump. A narrowed selection dumps a single file
// directly, or groups sibling files into one parent-directory tar stream;
// selected directories are materialized as empty directories, matching the
// existing exact-item selection contract. A raw single-file stream carries
// bytes only, so its mode comes from the anchored ls manifest; tar modes
// must agree with that same anchor. Every path, type, size, and mode is
// checked before a pinned staging fd is opened.
func extractManifestDump(ctx context.Context, dumper StreamDumper, snapshotID, root string, coverage, wanted []ManifestItem, ws *restoreWorkspace) error {
	if len(wanted) == 0 {
		return nil
	}
	all := make(map[string]ManifestItem, len(coverage))
	for _, it := range coverage {
		if err := validateDumpManifestItem(it); err != nil {
			return err
		}
		if _, exists := all[it.RelativePath]; exists {
			return errs.E(errs.CodeObservationStale, "anchored restore manifest contains duplicate paths", "path", it.RelativePath)
		}
		all[it.RelativePath] = it
	}
	groups := make(map[string][]ManifestItem)
	for _, it := range wanted {
		anchored, ok := all[it.RelativePath]
		if !ok || anchored.Type != it.Type || anchored.Size != it.Size || !sameOptionalMode(anchored.Mode, it.Mode) {
			return errs.E(errs.CodeObservationStale, "restore selection disagrees with the anchored manifest", "path", it.RelativePath)
		}
	}

	if sameDumpItems(coverage, wanted) {
		stream, err := dumper.Dump(ctx, snapshotID, root)
		if err != nil {
			return err
		}
		parseErr := parseResticTar(ctx, stream, root, all, ws, true)
		return finishDump(ctx, stream, parseErr)
	}

	for _, it := range wanted {
		if err := ctx.Err(); err != nil {
			return err
		}
		stagedRel, err := anchorStagedRel(root, it.RelativePath)
		if err != nil {
			return err
		}
		if it.Type == "dir" {
			// Restore selection is exact-item based. Publishing a selected
			// directory creates its name, while its unselected descendants
			// remain outside the decided set.
			if err := ws.mkdirStaged(stagedRel); err != nil {
				return err
			}
			continue
		}
		if it.Type != "file" {
			return errs.E(errs.CodeUnsupported, "restic dump selection carries a non-publishable type", "path", it.RelativePath, "type", it.Type)
		}
		parent := path.Dir(it.RelativePath)
		if parent == "." {
			parent = ""
		}
		groups[parent] = append(groups[parent], it)
	}
	parents := make([]string, 0, len(groups))
	for parent := range groups {
		parents = append(parents, parent)
	}
	sort.Strings(parents)
	for _, parent := range parents {
		files := groups[parent]
		if len(files) == 1 {
			it := files[0]
			stagedRel, err := anchorStagedRel(root, it.RelativePath)
			if err != nil {
				return err
			}
			stream, err := dumper.Dump(ctx, snapshotID, dumpPath(root, it.RelativePath))
			if err != nil {
				return err
			}
			if err := finishDump(ctx, stream, copyDumpFile(ctx, stream, ws, stagedRel, it.Size, it.Mode)); err != nil {
				return err
			}
			continue
		}
		// Sibling files share one parent-directory tar stream. Validate the
		// entire emitted subtree against the anchored coverage, but materialize
		// only the exact selected files. This keeps spawn count at one for a
		// representative same-directory batch without trusting extra entries.
		expectedSubtree := make(map[string]ManifestItem)
		for rel, it := range all {
			if parent == "" || (rel != parent && strings.HasPrefix(rel, parent+"/")) {
				expectedSubtree[rel] = it
			}
		}
		selectedFiles := make(map[string]bool, len(files))
		for _, it := range files {
			selectedFiles[it.RelativePath] = true
		}
		stream, err := dumper.Dump(ctx, snapshotID, dumpPath(root, parent))
		if err != nil {
			return err
		}
		parseErr := parseResticTarSelected(ctx, stream, root, expectedSubtree, selectedFiles, ws, true)
		if err := finishDump(ctx, stream, parseErr); err != nil {
			return err
		}
	}
	return nil
}

func validateDumpManifestItem(it ManifestItem) error {
	if err := validateRelPath(it.RelativePath); err != nil {
		return err
	}
	switch it.Type {
	case "dir":
		if it.Size != 0 {
			return errs.E(errs.CodeObservationStale, "anchored directory carries a non-zero size", "path", it.RelativePath, "size", fmt.Sprint(it.Size))
		}
	case "file":
		if it.Size < 0 {
			return errs.E(errs.CodeObservationStale, "anchored file carries a negative size", "path", it.RelativePath, "size", fmt.Sprint(it.Size))
		}
	default:
		return errs.E(errs.CodeUnsupported, "restore manifest contains a non-publishable node", "path", it.RelativePath, "type", it.Type)
	}
	if it.Mode != nil && *it.Mode&^uint32(0o777) != 0 {
		return errs.E(errs.CodeObservationStale, "anchored restore mode contains non-rwx bits", "path", it.RelativePath)
	}
	return nil
}

func sameOptionalMode(a, b *uint32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameDumpItems(all, wanted []ManifestItem) bool {
	if len(all) != len(wanted) {
		return false
	}
	want := make(map[string]ManifestItem, len(wanted))
	for _, it := range wanted {
		want[it.RelativePath] = it
	}
	for _, it := range all {
		other, ok := want[it.RelativePath]
		if !ok || other.RelativePath != it.RelativePath || other.Type != it.Type || other.Size != it.Size || !sameOptionalMode(other.Mode, it.Mode) {
			return false
		}
	}
	return true
}

func dumpPath(root, rel string) string {
	return path.Join(root, rel)
}

// finishDump settles one dump child after the consumer finished. The parse
// verdict and the child's wait outcome are TWO evidence classes (naslo-mb1m):
//
//   - parse success: the wait outcome is the whole story (nil = clean reap;
//     anything else the observed engine answer).
//   - parse verdict present: the typed parse conclusion is deterministic
//     evidence — the SAME defect settles the SAME from any stream position.
//     The Close that reaps the child induces an EPIPE death on a still-
//     writing child (EXEC_KILLED → ErrUncertain at the adapter); that kill is
//     an artifact of ABANDONING, not an outcome fact: it is recorded as
//     message-only evidence and never joined into the chain (a joined kill
//     family would flip the verdict to uncertain/interrupted).
//   - ctx facts FIRST (classify 同序, docs/lessons/concurrency.md §3): a
//     cancelled/deadlined ctx — surfacing as the parse error itself OR after
//     a kill raced the parked Read (the parse "truncated" word is then the
//     kill's artifact, not evidence) — keeps the unprovable-kill settlement:
//     joined, uncertain, interrupted.
//   - a NON-kill waitErr alongside a parse verdict is a real observation and
//     stays in the chain.
//
// Known corner, chosen deliberately: the restic.dump class's own 1h timeout
// kills mid-stream with the same flattened ErrUncertain as the induced EPIPE
// (the adapter folds the executil code into a message), so a timeout-killed
// stream whose parse word is the truncation artifact settles FAILED with the
// wait observation recorded in the message. Distinguishing the two kill
// causes needs a port change no confirmed requirement demands (纪律 10).
func finishDump(ctx context.Context, stream DumpStream, parseErr error) error {
	if parseErr != nil {
		_ = stream.Close()
	}
	waitErr := stream.Wait()
	if parseErr == nil {
		return waitErr
	}
	if ctxErr(parseErr) || ctx.Err() != nil {
		if waitErr != nil {
			return errors.Join(parseErr, waitErr)
		}
		return parseErr
	}
	if waitErr != nil && !errors.Is(waitErr, ErrUncertain) {
		return errors.Join(parseErr, waitErr)
	}
	if waitErr != nil {
		return fmt.Errorf("%w [dump child wait observed, not joined: %v]", parseErr, waitErr)
	}
	return parseErr
}

func copyDumpFile(ctx context.Context, stream DumpStream, ws *restoreWorkspace, stagedRel string, size int64, mode *uint32) error {
	// restic's single-file dump is raw content with no archive header. Its
	// permissions therefore come from the already-verified ls manifest.
	if size < 0 {
		return errs.E(errs.CodeSchemaInvalid, "restic dump file size is negative")
	}
	out, err := ws.createStagedExclusive(stagedRel, 0o600)
	if err != nil {
		return err
	}
	buf := make([]byte, 64*1024)
	remaining := size
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			_ = out.Close()
			return err
		}
		chunk := int64(len(buf))
		if remaining < chunk {
			chunk = remaining
		}
		n, rerr := io.ReadFull(stream, buf[:int(chunk)])
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				_ = out.Close()
				return fmt.Errorf("protection: write pinned dump staging file: %w", werr)
			}
			remaining -= int64(n)
		}
		if rerr != nil {
			_ = out.Close()
			return errs.E(errs.CodeDependencyBlocked, "restic dump file is truncated", "remaining", fmt.Sprint(remaining), "cause", rerr.Error())
		}
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("protection: close pinned dump staging file: %w", err)
	}
	var extra [1]byte
	n, rerr := stream.Read(extra[:])
	if n != 0 {
		return errs.E(errs.CodeDependencyBlocked, "restic dump file exceeds the anchored size", "size", fmt.Sprint(size))
	}
	if rerr != io.EOF {
		if rerr == nil {
			return errs.E(errs.CodeDependencyBlocked, "restic dump file did not terminate after the anchored size")
		}
		return fmt.Errorf("protection: read restic dump file terminator: %w", rerr)
	}
	if mode != nil {
		if err := ws.recordArchivePerm(stagedRel, *mode); err != nil {
			return err
		}
	}
	return nil
}

func parseResticTar(ctx context.Context, stream DumpStream, root string, expected map[string]ManifestItem, ws *restoreWorkspace, requireAll bool) error {
	return parseResticTarSelected(ctx, stream, root, expected, nil, ws, requireAll)
}

func parseResticTarSelected(ctx context.Context, stream DumpStream, root string, expected map[string]ManifestItem, selected map[string]bool, ws *restoreWorkspace, requireAll bool) error {
	want := make(map[string]ManifestItem, len(expected))
	for rel, it := range expected {
		want[dumpArchiveName(root, rel)] = it
	}
	if selected != nil {
		for rel := range selected {
			if _, ok := expected[rel]; !ok {
				return errs.E(errs.CodeObservationStale, "dump selection is outside the anchored archive subtree", "path", rel)
			}
		}
	}
	seen := make(map[string]bool, len(expected))
	maxBytes, ok := dumpArchiveBudget(expected)
	if !ok {
		return errs.E(errs.CodeSchemaInvalid, "anchored restore coverage exceeds the dump stream size budget")
	}
	var consumed int64
	readBlock := func() ([tarBlockSize]byte, error) {
		var block [tarBlockSize]byte
		n, err := io.ReadFull(stream, block[:])
		consumed += int64(n)
		if consumed > maxBytes {
			return block, errs.E(errs.CodeDependencyBlocked, "restic dump archive exceeds the anchored coverage size budget")
		}
		return block, err
	}
	zeroBlocks := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		block, err := readBlock()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return errs.E(errs.CodeDependencyBlocked, "restic dump archive is truncated before its end markers")
			}
			return err
		}
		if allZero(block[:]) {
			zeroBlocks++
			if zeroBlocks < 2 {
				continue
			}
			// The tar terminator is exactly two zero blocks. Refuse any
			// non-zero or partial trailer rather than silently ignoring it.
			for {
				trailer, terr := readBlock()
				if errors.Is(terr, io.EOF) {
					break
				}
				if terr != nil {
					return errs.E(errs.CodeDependencyBlocked, "restic dump archive has a truncated trailer")
				}
				if !allZero(trailer[:]) {
					return errs.E(errs.CodeDependencyBlocked, "restic dump archive has data after its end markers")
				}
			}
			if requireAll && len(seen) != len(expected) {
				missing := make([]string, 0, len(expected)-len(seen))
				for rel := range expected {
					if !seen[dumpArchiveName(root, rel)] {
						missing = append(missing, rel)
					}
				}
				return errs.E(errs.CodeDependencyBlocked, "restic dump archive omitted anchored manifest entries", "count", fmt.Sprint(len(missing)))
			}
			return nil
		}
		if zeroBlocks != 0 {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive has a single zero end marker")
		}
		name, typ, size, mode, err := parseDumpHeader(block[:])
		if err != nil {
			return err
		}
		item, ok := want[name]
		if !ok {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive names a path outside the anchored manifest", "path", name)
		}
		if seen[name] {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive repeats a manifest path", "path", name)
		}
		seen[name] = true
		if (typ == '5' && item.Type != "dir") || (typ == '0' && item.Type != "file") {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive type disagrees with the anchored manifest", "path", name, "archiveType", string(typ), "manifestType", item.Type)
		}
		if item.Mode != nil && uint32(mode)&0o777 != *item.Mode {
			return errs.E(errs.CodeDependencyBlocked,
				"restic dump archive mode disagrees with the anchored manifest",
				"path", item.RelativePath, "archive", fmt.Sprintf("%#o", uint32(mode)&0o777), "anchored", fmt.Sprintf("%#o", *item.Mode))
		}
		if typ == '5' {
			if size != 0 || item.Size != 0 {
				return errs.E(errs.CodeDependencyBlocked, "restic dump directory carries unexpected content", "path", name)
			}
			if selected == nil || selected[item.RelativePath] {
				stagedRel, err := anchorStagedRel(root, item.RelativePath)
				if err != nil {
					return err
				}
				if err := ws.mkdirStaged(stagedRel); err != nil {
					return err
				}
			}
			continue
		}
		if size != item.Size {
			return errs.E(errs.CodeDependencyBlocked, "restic dump file size disagrees with the anchored manifest", "path", item.RelativePath, "archive", fmt.Sprint(size), "anchored", fmt.Sprint(item.Size))
		}
		if selected != nil && !selected[item.RelativePath] {
			if err := copyTarPayload(ctx, stream, io.Discard, size, &consumed, maxBytes); err != nil {
				return err
			}
		} else {
			stagedRel, err := anchorStagedRel(root, item.RelativePath)
			if err != nil {
				return err
			}
			// Keep staging readable by the restore worker regardless of the
			// snapshot's ordinary permission bits. The validated rwx mode is
			// applied later through the opened fd, immediately before publish.
			out, err := ws.createStagedExclusive(stagedRel, 0o600)
			if err != nil {
				return err
			}
			if err := copyTarPayload(ctx, stream, out, size, &consumed, maxBytes); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return fmt.Errorf("protection: close pinned dump staging file: %w", err)
			}
			if err := ws.recordArchivePerm(stagedRel, uint32(mode)); err != nil {
				return err
			}
		}
	}
}

func dumpArchiveBudget(items map[string]ManifestItem) (int64, bool) {
	total := int64(2*tarBlockSize) + int64(len(items))*tarBlockSize*2
	for _, it := range items {
		if it.Type != "file" {
			continue
		}
		if it.Size < 0 {
			return 0, false
		}
		padded := it.Size
		if rem := padded % tarBlockSize; rem != 0 {
			padding := int64(tarBlockSize) - rem
			if padded > math.MaxInt64-padding {
				return 0, false
			}
			padded += padding
		}
		if padded > math.MaxInt64-total {
			return 0, false
		}
		total += padded
	}
	return total, true
}

func dumpArchiveName(root, rel string) string {
	return path.Join(strings.Trim(root, "/"), rel)
}

func parseDumpHeader(block []byte) (string, byte, int64, int64, error) {
	if len(block) != tarBlockSize {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive header has the wrong size")
	}
	if string(block[257:263]) != "ustar\x00" || string(block[263:265]) != "00" {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive metadata format is unsupported")
	}
	if !validTarChecksum(block) {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive header checksum is invalid")
	}
	name, err := tarTextField(block[0:100])
	if err != nil {
		return "", 0, 0, 0, err
	}
	prefix, err := tarTextField(block[345:500])
	if err != nil {
		return "", 0, 0, 0, err
	}
	if prefix != "" {
		name = prefix + "/" + name
	}
	typ := block[156]
	if typ == 0 {
		typ = '0'
	}
	if typ != '0' && typ != '5' {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive contains an unsupported node type", "type", fmt.Sprintf("%d", typ))
	}
	linkname, err := tarTextField(block[157:257])
	if err != nil || linkname != "" {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive carries link metadata")
	}
	mode, err := parseTarOctal(block[100:108])
	if err != nil || mode > math.MaxInt32 {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive mode field is invalid")
	}
	size, err := parseTarOctal(block[124:136])
	if err != nil {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive size field is invalid")
	}
	for _, field := range [][]byte{block[108:116], block[116:124], block[136:148], block[329:337], block[337:345]} {
		if _, err := parseTarOctal(field); err != nil {
			return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive numeric metadata is invalid")
		}
	}
	for _, field := range [][]byte{block[265:297], block[297:329]} {
		if _, err := tarTextField(field); err != nil {
			return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive owner metadata is invalid")
		}
	}
	if !allZero(block[500:512]) {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive header carries non-zero reserved metadata")
	}
	if typ == '5' {
		if strings.HasSuffix(name, "/") {
			name = strings.TrimSuffix(name, "/")
		}
	} else if strings.HasSuffix(name, "/") {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump file path has a directory suffix")
	}
	if !canonicalArchivePath(name) {
		return "", 0, 0, 0, errs.E(errs.CodeDependencyBlocked, "restic dump archive path is not canonical", "path", name)
	}
	return name, typ, size, mode, nil
}

func tarTextField(field []byte) (string, error) {
	end := len(field)
	for i, b := range field {
		if b == 0 {
			end = i
			for _, padding := range field[i:] {
				if padding != 0 {
					return "", errs.E(errs.CodeDependencyBlocked, "restic dump archive text field has non-zero padding")
				}
			}
			break
		}
	}
	return string(field[:end]), nil
}

func parseTarOctal(field []byte) (int64, error) {
	start, end := 0, len(field)
	for start < end && (field[start] == ' ' || field[start] == 0) {
		start++
	}
	for end > start && (field[end-1] == ' ' || field[end-1] == 0) {
		end--
	}
	if start == end {
		return 0, nil
	}
	var value int64
	for _, b := range field[start:end] {
		if b < '0' || b > '7' {
			return 0, fmt.Errorf("non-octal tar numeric field")
		}
		digit := int64(b - '0')
		if value > (math.MaxInt64-digit)/8 {
			return 0, fmt.Errorf("tar numeric field overflow")
		}
		value = value*8 + digit
	}
	return value, nil
}

func validTarChecksum(block []byte) bool {
	want, err := parseTarOctal(block[148:156])
	if err != nil {
		return false
	}
	var sum int64
	for i, b := range block {
		if i >= 148 && i < 156 {
			sum += int64(' ')
		} else {
			sum += int64(b)
		}
	}
	return sum == want
}

func canonicalArchivePath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsRune(name, 0) || path.Clean(name) != name || strings.Contains(name, "//") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return false
		}
	}
	return true
}

func copyTarPayload(ctx context.Context, r io.Reader, out io.Writer, size int64, consumed *int64, maxBytes int64) error {
	buf := make([]byte, 64*1024)
	remaining := size
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := int64(len(buf))
		if remaining < chunk {
			chunk = remaining
		}
		n, err := io.ReadFull(r, buf[:int(chunk)])
		*consumed += int64(n)
		if *consumed > maxBytes {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive exceeds the anchored coverage size budget")
		}
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return fmt.Errorf("protection: write pinned dump staging file: %w", werr)
			}
			remaining -= int64(n)
		}
		if err != nil {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive file is truncated", "remaining", fmt.Sprint(remaining))
		}
	}
	padding := (tarBlockSize - size%tarBlockSize) % tarBlockSize
	if padding > 0 {
		var pad [tarBlockSize]byte
		n, err := io.ReadFull(r, pad[:int(padding)])
		*consumed += int64(n)
		if *consumed > maxBytes {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive exceeds the anchored coverage size budget")
		}
		if err != nil {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive padding is truncated")
		}
		if !allZero(pad[:int(padding)]) {
			return errs.E(errs.CodeDependencyBlocked, "restic dump archive file padding is non-zero")
		}
	}
	return nil
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}
