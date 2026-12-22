package storage

// quota_so1g_test.go — USER 层「可区分拒绝」语义验收(naslo-so1g 语义面,
// naslo-ii0m 锚在位后的更新):USER 层写面台账已锚定在位(登记即锚定 +
// 写面结算记账),登记过的限额正常放行;「可区分拒绝」保留给台账缺席的
// 限额行(直插/历史遗留,未经登记锚定——属主无从归因)——拒绝携带结构性
// 归因(reason=USER_LAYER_NO_POSIX_ANCHOR,消息点名锚缺席),不混同于
// SHARED_FOLDER 腿普通的「还没观察到」,也绝不折算为零放行(fail-open)。
// 本文件钉两处:
//   - 写拒绝文案可区分:USER 腿的拒绝携带结构性归因,SHARED_FOLDER 腿
//     是普通「还没观察到」——两种拒绝可区分是 so1g 的验收线;
//   - LayerUsageObservable 真值表:读回投影按层携带的观察通道声明与观
//     察面单源一致(SHARED_FOLDER du 走树在位,USER 写面台账在位)。

import (
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

func TestUserLayerRefusalIsDistinguishable(t *testing.T) {
	now := time.Now()
	spaceUID := ids.NewUID("spc-")
	// 未经登记锚定的 USER 限额行(台账缺席的现状形状:直插/历史遗留)。
	userClaim := QuotaClaim{
		Limit: QuotaLimit{
			UID: ids.NewUID("qta-"), Layer: string(QuotaLayerUser),
			SubjectUID: ids.NewUID("usr-"), ScopeUID: spaceUID, LimitBytes: 500,
		},
	}
	err := EvaluateWrite(now, time.Minute, 1, userClaim)
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("unanchored user claim: want OBSERVATION_STALE, got %v", err)
	}
	var ue *errs.Error
	if !errors.As(err, &ue) {
		t.Fatalf("typed error required, got %T: %v", err, err)
	}
	if !strings.Contains(ue.Message, "no POSIX owner mapping") {
		t.Fatalf("user refusal must name the structural absence, got %q", ue.Message)
	}
	if reason := quotaErrDetail(t, err, "reason"); reason != SkipUserNoPosixAnchor {
		t.Fatalf("reason detail = %q, want %s", reason, SkipUserNoPosixAnchor)
	}

	// 对照腿:SHARED_FOLDER 同输入形态是普通「还没观察到」,不带结构性
	// 缺席归因——两种拒绝可区分是 so1g 的验收线,不是措辞偏好。
	folderClaim := QuotaClaim{Limit: QuotaLimit{
		UID: ids.NewUID("qta-"), Layer: string(QuotaLayerSharedFolder),
		SubjectUID: ids.NewUID("shf-"), ScopeUID: spaceUID, LimitBytes: 500,
	}}
	ferr := EvaluateWrite(now, time.Minute, 1, folderClaim)
	if !errs.Is(ferr, errs.CodeObservationStale) {
		t.Fatalf("unobserved folder claim: want OBSERVATION_STALE, got %v", ferr)
	}
	var fe *errs.Error
	if !errors.As(ferr, &fe) {
		t.Fatalf("typed error required, got %T: %v", ferr, ferr)
	}
	if strings.Contains(fe.Message, "POSIX") {
		t.Fatalf("folder refusal must stay the plain never-observed wording, got %q", fe.Message)
	}
	if _, ok := fe.Details["reason"]; ok {
		t.Fatalf("folder refusal must not carry the user-layer structural reason, got %v", fe.Details)
	}
}

func TestLayerUsageObservableTruthTable(t *testing.T) {
	if !LayerUsageObservable(QuotaLayerSharedFolder) {
		t.Fatalf("SHARED_FOLDER walk observation is in place, want true")
	}
	if !LayerUsageObservable(QuotaLayerUser) {
		t.Fatalf("USER layer write-face ledger is in place (naslo-ii0m), want true")
	}
	if LayerUsageObservable(QuotaLayer("NOT_A_LAYER")) {
		t.Fatalf("layers outside the vocabulary must report false, got true")
	}
}
