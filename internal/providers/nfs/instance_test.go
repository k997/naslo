package nfs

// 实例身份面测试族(naslo-0u2h;形状照 smb instance_test.go 裁剪):指纹
// 判据(路径 ⊕ UID)、managed header 标记解析、出示纪律(锚不在场/外来
// 内容 = typed IDENTITY_UNVERIFIED,绝不猜测归属)。
//
// 与登记面的联动(Register 去重/争执落库)在 cmd/nasd 装配钉测与
// internal/providers/instance 包内覆盖;本文件钉 Provider 侧出示半边。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

func attestSpec(t *testing.T) Spec {
	t.Helper()
	return Spec{FragmentPath: filepath.Join(t.TempDir(), "naslo.exports"), Address: "127.0.0.1"}
}

func writeAttestFragment(t *testing.T, spec Spec, body string) {
	t.Helper()
	if err := os.WriteFile(spec.FragmentPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func renderForUID(uid string) RenderInput {
	return RenderInput{InstanceUID: uid, Exports: []ExportSpec{
		{Path: "/srv/nas/media", Clients: []ClientSpec{{Pattern: "192.168.1.0/24"}}},
	}}
}

// TestInstanceFingerprintStableAcrossEntrances:同一(路径, UID)出示同一
// 指纹——配置入口与装配入口的多次出示归一同一指纹(§3.2 多入口只登记一
// 份);UID 不同 = 不同部署,永不与旧登记同键(lim.2 判据的 NFS 面)。
func TestInstanceFingerprintStableAcrossEntrances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "naslo.exports")
	fp1, err := InstanceFingerprint(path, verticalUID)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	fp2, err := InstanceFingerprint(filepath.Join(filepath.Dir(path), ".", "naslo.exports"), verticalUID)
	if err != nil {
		t.Fatalf("fingerprint (normalized path): %v", err)
	}
	if fp1 != fp2 {
		t.Fatalf("same path+uid must present one fingerprint: %q vs %q", fp1, fp2)
	}
	if !strings.HasPrefix(fp1, "nfs-cfg-v1:") {
		t.Fatalf("fingerprint %q must carry the provider's scheme prefix", fp1)
	}
	other, err := InstanceFingerprint(path, "pin-rebuilt000000000000000")
	if err != nil {
		t.Fatalf("fingerprint (other uid): %v", err)
	}
	if other == fp1 {
		t.Fatal("a same-path rebuild with a different minted uid must never share the registration key")
	}
	for name, tc := range map[string]struct{ path, uid string }{
		"relative path": {"srv/nas.exports", verticalUID},
		"bad uid":       {path, "not-an-instance-id"},
	} {
		if _, err := InstanceFingerprint(tc.path, tc.uid); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", name, err)
		}
	}
}

// TestManagedUIDParsesMintedMarker:managed header 是 UID 的唯一锚——渲染
// 产物读回、合法 UID 放行;外来内容/无 UID 的前代头/走样 UID 一律
// ok=false(出示不了证据,绝不猜测归属)。
func TestManagedUIDParsesMintedMarker(t *testing.T) {
	art, err := Render(renderForUID(verticalUID))
	if err != nil {
		t.Fatal(err)
	}
	uid, ok := ManagedUID(art.Body)
	if !ok || uid != verticalUID {
		t.Fatalf("ManagedUID(rendered) = %q %v, want the minted uid", uid, ok)
	}
	for name, body := range map[string]string{
		"foreign content":    "/srv/nas/media *(rw,insecure)\n",
		"header without uid": "# Managed by naslo (nfs provider). Do not edit: NAS-owned fragment.\n/srv/nas/media 192.168.1.0/24(rw,sync,root_squash,no_subtree_check,secure)\n",
		"malformed uid":      strings.Replace(art.Body, verticalUID, "pin-short", 1),
		"empty body":         "",
	} {
		if uid, ok := ManagedUID(body); ok {
			t.Errorf("%s: ManagedUID = %q, want ok=false (no attestation anchor)", name, uid)
		}
	}
}

// TestAttestInstanceAnchorDiscipline:出示纪律——片段缺席/不可读/外来内
// 容/标记损坏/语法损坏全部 typed IDENTITY_UNVERIFIED(fail-closed,§3.2
// 「无法重验时拒绝管理写入」);锚与语法齐全时出示与指纹判据一致的证据。
func TestAttestInstanceAnchorDiscipline(t *testing.T) {
	spec := attestSpec(t)
	// 缺席 = 出示不了(首落盘前的合法空态由装配闸的 stat 分支处理,不出
	// 示路径 typed 拒绝)。
	if _, err := AttestInstance(spec); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("absent fragment = %v, want IDENTITY_UNVERIFIED", err)
	}

	// 渲染产物在场 = 可验延续,指纹与登记判据逐字一致。
	art, err := Render(renderForUID(verticalUID))
	if err != nil {
		t.Fatal(err)
	}
	writeAttestFragment(t, spec, art.Body)
	ev, err := AttestInstance(spec)
	if err != nil {
		t.Fatalf("attest rendered fragment: %v", err)
	}
	want, err := InstanceFingerprint(spec.FragmentPath, verticalUID)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Provider != ProviderKind || ev.Fingerprint != want {
		t.Fatalf("evidence = %+v, want provider %q with the registered fingerprint", ev, ProviderKind)
	}

	// 外来内容/无 UID 头/走样 UID/语法损坏 = 出示不了。
	for name, body := range map[string]string{
		"foreign content":    "/srv/nas/media *(rw,insecure)\n",
		"header without uid": "# Managed by naslo (nfs provider). Do not edit: NAS-owned fragment.\n/srv/nas/media 192.168.1.0/24(rw,sync,root_squash,no_subtree_check,secure)\n",
		"malformed uid":      strings.Replace(art.Body, verticalUID, "pin-short", 1),
		"unparseable body":   managedHeaderFor(verticalUID) + "not an exports line at all\n",
	} {
		writeAttestFragment(t, spec, body)
		if _, err := AttestInstance(spec); !errs.Is(err, instance.CodeIdentityUnverified) {
			t.Errorf("%s: err = %v, want IDENTITY_UNVERIFIED (never guess ownership)", name, err)
		}
	}
}
