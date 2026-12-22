package container

// digest.go — 本地镜像 digest 读回(naslo-vpve):跨版本升级的拉取腿在注册
// 表拒绝(镜像代理限流/离线部署)时,以"本地镜像的 RepoDigest 与版本支持
// 矩阵的钉值逐字相等"证明目标镜像在场——固定 digest 由此从"上游核对事
// 实"变成部署面可执行的判据。读回是引擎自己的事实:没有 RepoDigest 记录
// (load 进来的镜像)= 可证的缺席,不是猜测。

import (
	"context"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// CmdImageDigest is the receipt/park vocabulary word for the local image
// digest read-back leg.
const CmdImageDigest = "image-digest"

// ImageInspectDigestArgs builds the one-image digest read: docker image
// inspect --format of the RepoDigests list joined by comma (an image with
// no registry record answers the empty string — a proven absence, not a
// failure).
func ImageInspectDigestArgs(ref string) []string {
	return []string{"image", "inspect", ref, "--format", "{{join .RepoDigests \",\"}}"}
}

// ImageDigest reads one local image's recorded registry digest (the
// "repo@sha256:..." form the engine stored at pull time). Known with an
// empty Observed is a proven absence of a digest record; Known=false is an
// unprovable read (kill/unparseable after 重驱+裁决) and degrades to the
// typed RuntimeUnavailable — the caller must treat that as "presence
// unproven", never as "present".
func (p *Provider) ImageDigest(ctx context.Context, ref string) (Receipt[string], error) {
	if !imageRefRe.MatchString(ref) || len(ref) > 512 {
		return Receipt[string]{Command: CmdImageDigest}, errs.E(errs.CodeSchemaInvalid,
			"container: image ref is outside the pinned grammar", "ref", ref)
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[string]{Command: CmdImageDigest}, err
	}
	args := ImageInspectDigestArgs(ref)
	r := p.settle(ctx, Leg{Command: CmdImageDigest, Class: ClassImageInspectDigest},
		args, p.env,
		func(_ context.Context, res executil.Result) (string, error) {
			return parseImageDigest(res.Stdout)
		},
		p.rerunAdjudicator("", func(res executil.Result) (string, error) {
			return parseImageDigest(res.Stdout)
		}, ClassImageInspectDigest, args))
	return r, r.Err
}

// parseImageDigest keeps the first "repo@sha256:..." record (a multi-repo
// image lists several; the sha256 suffix is the digest fact, the repo name
// is the same image under another name). An empty answer is a proven
// absence of any registry record.
func parseImageDigest(stdout []byte) (string, error) {
	for _, item := range strings.Split(strings.TrimSpace(string(stdout)), ",") {
		item = strings.TrimSpace(item)
		at := strings.IndexByte(item, '@')
		if at < 0 {
			continue
		}
		digest := item[at+1:]
		if strings.HasPrefix(digest, "sha256:") {
			return digest, nil
		}
	}
	return "", nil
}
