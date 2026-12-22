package s3gateway

// planinput.go — 落盘 plan 的读回面(naslo-ppx;装配/观察面的最小补口)。
// plan 文件是确认基线锚(§3.2;control.go Persist 的落盘产物):重启后
// NAS 进程内没有运行代际,观察面与影响面申报仍需要一份 RenderInput——
// 唯一诚实来源是落盘 plan 自己(不是记忆、不是猜测、不是默认值回填)。
//
// 判据:parsePlan(观察核)解析 → 逐字段映射回 RenderInput → 交给 Render
// 重发射(digest 全等 = 读回的就是这一代;Observe 内部走同一链)。端点的
// Trusted 置 true:落盘 plan 本身就是装配可信界面声明的持久事实(渲染门
// 在首落盘时已验),读回面按声明重建,不重走可信门、也不发明第二次声明。

import (
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// PlanInputOf rebuilds a RenderInput from persisted plan bytes. The result
// re-renders byte-identically to the persisted generation (same emission
// core; Trusted carried as the persisted assembly declaration). A plan
// without the NAS-managed header typed-refuses under IDENTITY_UNVERIFIED
// (the render surface lost its marker:出示不了证据,重新登记).
func PlanInputOf(body string) (RenderInput, error) {
	uid, ok := ManagedUID(body)
	if !ok {
		return RenderInput{}, errs.E(instance.CodeIdentityUnverified,
			"s3gateway plan: the persisted plan does not carry the NAS-managed header with a minted instance id; the provider refuses to read a deployment it cannot attest")
	}
	parsed, err := parsePlan(body)
	if err != nil {
		return RenderInput{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("s3gateway plan: the persisted plan does not parse as a serving plan: %v", err))
	}
	in := RenderInput{
		InstanceUID:   uid,
		Endpoint:      Endpoint{Address: parsed.Gateway.Address, Port: parsed.Gateway.Port, Trusted: true},
		Region:        parsed.Region,
		RootPath:      parsed.Root,
		IamDir:        parsed.Iam,
		HealthPath:    parsed.Health,
		Metadata:      parsed.Metadata,
		SidecarDir:    parsed.SidecarDir,
		ReadOnly:      parsed.ReadOnly,
		BucketLinks:   parsed.BucketLinks,
		VersioningDir: parsed.VersioningDir,
	}
	if parsed.Admin != nil {
		in.AdminEndpoint = &Endpoint{Address: parsed.Admin.Address, Port: parsed.Admin.Port, Trusted: true}
	}
	if !parsed.TLSOff {
		in.TLS = TLS{CertPath: parsed.TLSCert, KeyPath: parsed.TLSKey}
	}
	for _, b := range parsed.Buckets {
		in.Buckets = append(in.Buckets, BucketSpec{Name: b.Name, DirName: b.DirName, Grants: b.Grants})
	}
	return in, nil
}

// DigestOfBody is the SHA-256 hex digest of plan bytes (the baseline token
// callers carry across submissions and the observation view publishes; the
// same encoding the renderer and the baseline re-verification use).
func DigestOfBody(body string) string {
	return digestOf(body)
}
