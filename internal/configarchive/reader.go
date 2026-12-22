package configarchive

// reader.go — 受限 tar 成员白名单读面(原 protection.readConfigTar 与
// recovery.readArchiveTar 的逐字合并;两侧差异只有 typed 码与消息前缀,
// 经 Namespace 注入)。恰 manifest.json + snapshot.db 两个常规文件成员;
// 预算在读之前按 tar 头检查;manifest 严格 JSON;快照边读边算 digest,
// 与 manifest 记载相等才交付。

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// ReadTar 解析解密后的受限 tar,交付 (manifest, manifest 字节 digest,
// 快照落盘路径)。workDir 必须已存在;快照写为 workDir/MemberSnapshot
// (0600),digest 不匹配等一切拒绝都不撤销该文件——交付/清理是调用方
// (域)的裁决。
func ReadTar(tarPath, workDir string, ns Namespace) (Manifest, string, string, error) {
	var manifest Manifest
	f, err := os.Open(tarPath)
	if err != nil {
		return manifest, "", "", fmt.Errorf("%s: open decrypted archive: %w", ns.Prefix, err)
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(f)
	var seenManifest, seenSnapshot bool
	var manifestBytes []byte
	var snapshotDigest string
	snapshotPath := filepath.Join(workDir, MemberSnapshot)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			// 截断/损坏在 tar 面就是读错误——单一 typed 拒绝。
			return manifest, "", "", ns.invalid("config archive is corrupt or truncated", "cause", err.Error())
		}
		if hdr.Typeflag != tar.TypeReg {
			return manifest, "", "", ns.invalid(fmt.Sprintf("archive member %q is not a regular file", hdr.Name))
		}
		switch hdr.Name {
		case MemberManifest:
			if seenManifest {
				return manifest, "", "", ns.invalid("archive carries duplicate manifest.json")
			}
			seenManifest = true
			if hdr.Size > MaxManifestBytes {
				return manifest, "", "", errs.E(errs.CodePayloadTooLarge,
					ns.Prefix+": manifest exceeds the budget", "budget", fmt.Sprint(MaxManifestBytes))
			}
			manifestBytes, err = ReadBounded(tr, hdr.Size, MaxManifestBytes)
			if err != nil {
				return manifest, "", "", ns.invalid("manifest member is corrupt or oversized", "cause", err.Error())
			}
		case MemberSnapshot:
			if seenSnapshot {
				return manifest, "", "", ns.invalid("archive carries duplicate snapshot.db")
			}
			seenSnapshot = true
			// 预算前置:头声明的超大成员在读之前拒绝。
			if hdr.Size > MaxSnapshotBytes {
				return manifest, "", "", errs.E(errs.CodePayloadTooLarge,
					ns.Prefix+": snapshot member exceeds the budget", "budget", fmt.Sprint(MaxSnapshotBytes))
			}
			hash := sha256.New()
			sink := io.MultiWriter(hash)
			if err := WriteFileBounded(tr, sink, snapshotPath, hdr.Size, MaxSnapshotBytes); err != nil {
				return manifest, "", "", ns.invalid("snapshot member is corrupt or oversized", "cause", err.Error())
			}
			snapshotDigest = hex.EncodeToString(hash.Sum(nil))
		default:
			// 成员白名单之外一律拒绝:没有第三种成员,也就没有
			// 路径遍历、符号链接与隐藏载荷的容身之处。
			return manifest, "", "", ns.invalid(fmt.Sprintf("archive member %q is outside the config archive whitelist", hdr.Name))
		}
	}
	if !seenManifest || !seenSnapshot {
		return manifest, "", "", ns.invalid("config archive is missing a required member (manifest.json, snapshot.db)")
	}
	if err := jsonx.DecodeStrict(manifestBytes, &manifest); err != nil {
		return manifest, "", "", ns.invalid("manifest is not a naslo config manifest", "cause", err.Error())
	}
	if manifest.Format != Format || manifest.FormatVersion != FormatVersion {
		return manifest, "", "", ns.invalid(
			fmt.Sprintf("archive is %q format version %d, want %q version %d",
				manifest.Format, manifest.FormatVersion, Format, FormatVersion))
	}
	if manifest.SnapshotDigest != snapshotDigest {
		return manifest, "", "", ns.invalid("snapshot digest does not match the manifest (tampered or torn archive)",
			"manifest", ShortDigest(manifest.SnapshotDigest), "actual", ShortDigest(snapshotDigest))
	}
	return manifest, ManifestDigest(manifestBytes), snapshotPath, nil
}

// ReadBounded 恰好读 n 字节(超界读不下 = 拒绝)。
func ReadBounded(r io.Reader, n, max int64) ([]byte, error) {
	if n > max {
		return nil, fmt.Errorf("member size %d exceeds budget %d", n, max)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// WriteFileBounded 把成员流写盘(同时喂 digest),字节数恰 n:读出
// 更多 = 谎报头的包,拒绝。
func WriteFileBounded(r io.Reader, extra io.Writer, path string, n, max int64) error {
	if n > max {
		return fmt.Errorf("member size %d exceeds budget %d", n, max)
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	written, err := io.Copy(io.MultiWriter(out, extra), io.LimitReader(r, n))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if written != n {
		return fmt.Errorf("member declared %d bytes but carried %d", n, written)
	}
	return nil
}
