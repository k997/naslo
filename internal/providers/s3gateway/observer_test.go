package s3gateway

// 观察器钉测(naslo-lim.5):plan 语法解析 golden、重发射 digest 全等、
// 漂移分类、三态折叠、L2 分诊(假面 + 假代际)。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func observeInput() RenderInput {
	return RenderInput{
		InstanceUID: testInstanceUID,
		Endpoint:    Endpoint{Address: "127.0.0.1", Port: 7480},
		Region:      "us-east-1",
		RootPath:    "/srv/naslo/s3gw/inst/root",
		IamDir:      "/srv/naslo/s3gw/inst/iam",
		HealthPath:  "/health",
		Metadata:    MetadataXattr,
		BucketLinks: true,
		Buckets: []BucketSpec{
			{Name: "media", DirName: "media", Grants: []Grant{
				{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:GetObject", "s3:ListBucket"}},
			}},
			{Name: "docs", DirName: "docs"},
		},
	}
}

// liveFace 是观察面的假代际。
type liveFace struct {
	alive  bool
	body   string
	digest string
	base   string
	health string
}

func (f *liveFace) Alive() bool        { return f.alive }
func (f *liveFace) PlanDigest() string { return f.digest }
func (f *liveFace) PlanBody() string   { return f.body }
func (f *liveFace) Endpoint() string   { return f.base }
func (f *liveFace) HealthPath() string { return f.health }

func TestParsePlanGoldenAndRoundtrip(t *testing.T) {
	art, err := Render(observeInput())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	parsed, err := parsePlan(art.Body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Gateway.Port != 7480 || parsed.Root != "/srv/naslo/s3gw/inst/root" ||
		parsed.Region != "us-east-1" || parsed.Health != "/health" ||
		!parsed.TLSOff || parsed.Metadata != MetadataXattr || parsed.ReadOnly || !parsed.BucketLinks {
		t.Fatalf("parsed instance fields drifted: %+v", parsed)
	}
	if len(parsed.Buckets) != 2 {
		t.Fatalf("parsed %d buckets, want 2", len(parsed.Buckets))
	}
	if len(parsed.Buckets[1].Grants) != 1 || parsed.Buckets[1].Grants[0].Account != "AKIA01ROETESTKEY" ||
		len(parsed.Buckets[1].Grants[0].Actions) != 2 {
		t.Fatalf("parsed grants drifted: %+v", parsed.Buckets[1].Grants)
	}
	// 重发射 digest 全等(同一发射核)。
	if got := digestOf(observedPlanBody(parsed)); got != art.Digest {
		t.Fatalf("re-emission digest %s != rendered %s", got, art.Digest)
	}
}

func TestParsePlanMissingLineIsDriftNotDefault(t *testing.T) {
	// naslo-5cq:观察侧绝不给缺行补默认。缺 region 行(渲染核总发射)
	// = 语法拒绝 → L3 Drift,不是「用默认 region 补齐后 Match」。
	art, _ := Render(observeInput())
	stripped := strings.Replace(art.Body, "region us-east-1\n", "", 1)
	if _, err := parsePlan(stripped); err == nil {
		t.Fatal("a plan missing a required line must refuse to parse")
	}
	l3 := CompareLoaded(art, stripped)
	if l3.Outcome != PlanDrift {
		t.Fatalf("missing line must fold to Drift, got %+v", l3)
	}
}

func TestCompareLoadedPaths(t *testing.T) {
	art, _ := Render(observeInput())
	if r := CompareLoaded(art, art.Body); r.Outcome != PlanMatch {
		t.Fatalf("byte-identical body must Match, got %+v", r)
	}
	if r := CompareLoaded(art, ""); r.Outcome != PlanUnknown {
		t.Fatalf("no body must stay Unknown, got %+v", r)
	}
	// 语义不变的字节漂移(注释行)→ 重发射复原 → 仍判 Drift(字节已变,
	// 如实携带诊断)。
	commented := strings.Replace(art.Body, managedHeaderFor(testInstanceUID), managedHeaderFor(testInstanceUID)+"# hand note\n", 1)
	if r := CompareLoaded(art, commented); r.Outcome != PlanDrift {
		t.Fatalf("byte drift must be Drift even when re-emission matches, got %+v", r)
	}
	// 语义漂移(grant 行被删)→ 重发射 digest 变 → Drift。
	drifted := strings.Replace(art.Body, "grant media AKIA01ROETESTKEY s3:GetObject s3:ListBucket\n", "", 1)
	if r := CompareLoaded(art, drifted); r.Outcome != PlanDrift || r.ObservedDigest == r.ExpectedDigest {
		t.Fatalf("semantic drift must be Drift with distinct digests, got %+v", r)
	}
}

func TestObserveAttributionNoLiveChildIsNegativeWithoutProbe(t *testing.T) {
	// 归属纪律:没有本进程子进程时不做外部探测——第三方监听者永不冒充。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no external probe may run without a live child: %s %s", r.Method, r.URL)
	}))
	defer srv.Close()

	in := observeInput()
	client := NewClient(srv.URL, "AK", "SK", "us-east-1", false)
	art, _ := Render(in)
	live := &liveFace{alive: false, body: art.Body, digest: art.Digest, base: srv.URL, health: "/health"}
	obs, err := Observe(context.Background(), client, live, in, ProbeCredentials{AccessKey: "AK", SecretKey: "SK"})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Reachability.Outcome != Unreachable || obs.Face.Outcome != FaceNotServed {
		t.Fatalf("dead child must answer confirmed negatives, got %+v", obs)
	}
	if obs.Availability != "Unavailable" {
		t.Fatalf("availability = %q", obs.Availability)
	}
}

func TestObserveProbeCredentialsUnwiredIsUnknown(t *testing.T) {
	// 探测凭据未接线:L2 如实 Unknown(不可观察 ≠ 健康),绝不虚标。
	in := observeInput()
	art, _ := Render(in)
	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: "http://127.0.0.1:1", health: "/health"}
	obs, err := Observe(context.Background(), NewClient(live.base, "", "", "us-east-1", false), live, in, ProbeCredentials{})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Face.Outcome != FaceUnknown || obs.Availability != "Unknown" {
		t.Fatalf("unwired probe must fold to Unknown, got %+v", obs)
	}
}

func TestObserveFullPositiveFoldsAvailable(t *testing.T) {
	in := observeInput()
	art, _ := Render(in)
	policyMedia := policyDocument("media", []Grant{
		{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:GetObject", "s3:ListBucket"}},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/health":
			w.Write([]byte("OK"))
		case r.URL.Path == "/" && r.Method == http.MethodGet:
			w.Write([]byte(mustReadTestdata(t, "listbuckets.xml")))
		case r.URL.Path == "/media" && r.Method == http.MethodHead:
			w.WriteHeader(200)
		case r.URL.Path == "/docs" && r.Method == http.MethodHead:
			w.WriteHeader(200)
		case r.URL.Path == "/media" && r.URL.RawQuery == "policy":
			w.Write([]byte(policyMedia))
		case r.URL.Path == "/docs" && r.URL.RawQuery == "policy":
			w.WriteHeader(404)
			w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchBucketPolicy</Code><Message>The bucket policy does not exist.</Message><RequestId>R</RequestId><HostId>H</HostId></Error>`))
		default:
			t.Errorf("unexpected probe leg %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()

	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: srv.URL, health: "/health"}
	obs, err := Observe(context.Background(), NewClient(srv.URL, "AK", "SK", "us-east-1", false), live, in,
		ProbeCredentials{AccessKey: "AK", SecretKey: "SK"})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Reachability.Outcome != Reachable || obs.Face.Outcome != FaceServed || obs.Plan.Outcome != PlanMatch {
		t.Fatalf("all-positive fixture must answer positive on every axis: %+v", obs)
	}
	if obs.Availability != "Available" {
		t.Fatalf("availability = %q", obs.Availability)
	}
	for _, p := range obs.Face.Probes {
		if p.Verdict != ProbePositive {
			t.Fatalf("probe %s verdict = %s (%s)", p.Bucket, p.Verdict, p.Detail)
		}
	}
	if obs.Face.Probes[0].PolicyMatch != PolicyAbsentDeclared || obs.Face.Probes[1].PolicyMatch != PolicyEqual {
		t.Fatalf("policy match shapes drifted: %+v", obs.Face.Probes)
	}
}

func TestObservePolicyDriftIsNegative(t *testing.T) {
	in := observeInput()
	art, _ := Render(in)
	// 活体策略多了一个动作(与 plan 不全等)。
	driftedPolicy := strings.Replace(
		policyDocument("media", []Grant{{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:GetObject", "s3:ListBucket"}}}),
		`"Action": ["s3:GetObject", "s3:ListBucket"]`,
		`"Action": ["s3:DeleteObject", "s3:GetObject", "s3:ListBucket"]`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/health":
			w.Write([]byte("OK"))
		case r.URL.Path == "/" && r.Method == http.MethodGet:
			w.Write([]byte(mustReadTestdata(t, "listbuckets.xml")))
		case r.Method == http.MethodHead:
			w.WriteHeader(200)
		case r.URL.Path == "/media" && r.URL.RawQuery == "policy":
			w.Write([]byte(driftedPolicy))
		case r.URL.Path == "/docs" && r.URL.RawQuery == "policy":
			w.WriteHeader(404)
			w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchBucketPolicy</Code><Message>The bucket policy does not exist.</Message><RequestId>R</RequestId><HostId>H</HostId></Error>`))
		default:
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()

	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: srv.URL, health: "/health"}
	obs, err := Observe(context.Background(), NewClient(srv.URL, "AK", "SK", "us-east-1", false), live, in,
		ProbeCredentials{AccessKey: "AK", SecretKey: "SK"})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Face.Outcome != FaceNotServed || obs.Availability != "Unavailable" {
		t.Fatalf("policy drift must be a confirmed negative, got %+v", obs)
	}
	var drifted *BucketProbe
	for i, p := range obs.Face.Probes {
		if p.Bucket == "media" {
			drifted = &obs.Face.Probes[i]
		}
	}
	if drifted == nil || drifted.PolicyMatch != PolicyDrifted {
		t.Fatalf("the drifted probe must carry PolicyDrifted, got %+v", obs.Face.Probes)
	}
}

func TestObserveBucket404IsNegative(t *testing.T) {
	in := observeInput()
	art, _ := Render(in)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/health":
			w.Write([]byte("OK"))
		case r.URL.Path == "/" && r.Method == http.MethodGet:
			w.Write([]byte(mustReadTestdata(t, "listbuckets.xml")))
		case r.Method == http.MethodHead && r.URL.Path == "/media":
			w.WriteHeader(200)
		case r.Method == http.MethodHead:
			w.WriteHeader(404)
			w.Write([]byte(mustReadTestdata(t, "error-nosuchbucket.xml")))
		case r.URL.Path == "/media" && r.URL.RawQuery == "policy":
			w.Write([]byte(policyDocument("media", []Grant{
				{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:GetObject", "s3:ListBucket"}},
			})))
		default:
			t.Errorf("unexpected probe leg %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()

	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: srv.URL, health: "/health"}
	obs, err := Observe(context.Background(), NewClient(srv.URL, "AK", "SK", "us-east-1", false), live, in,
		ProbeCredentials{AccessKey: "AK", SecretKey: "SK"})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Face.Outcome != FaceNotServed {
		t.Fatalf("missing bucket must be a confirmed negative, got %+v", obs)
	}
	var missing *BucketProbe
	for i, p := range obs.Face.Probes {
		if p.Bucket == "docs" {
			missing = &obs.Face.Probes[i]
		}
	}
	if missing == nil || missing.Verdict != ProbeNegative || missing.Present != "no" {
		t.Fatalf("the absent bucket probe must be negative/no, got %+v", obs.Face.Probes)
	}
}

func TestObserveHead403IsUndecided(t *testing.T) {
	// S3 语义:403 同时掩盖「缺席」与「无权」——不猜,如实 Unknown。
	in := observeInput()
	in.Buckets = in.Buckets[:1]
	art, _ := Render(in)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/health" {
			w.Write([]byte("OK"))
			return
		}
		w.WriteHeader(500)
	}))
	defer srv.Close()

	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: srv.URL, health: "/health"}
	obs, err := Observe(context.Background(), NewClient(srv.URL, "AK", "SK", "us-east-1", false), live, in,
		ProbeCredentials{AccessKey: "AK", SecretKey: "SK"})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Face.Outcome != FaceUnknown || obs.Availability != "Unknown" {
		t.Fatalf("403 must stay undecided, got %+v", obs)
	}
}

func TestFoldAvailabilityMatrix(t *testing.T) {
	cases := []struct {
		l1   L1Outcome
		l2   L2Outcome
		l3   L3Outcome
		want string
	}{
		{Reachable, FaceServed, PlanMatch, "Available"},
		{L1Unknown, FaceServed, PlanMatch, "Unknown"},
		{Reachable, FaceUnknown, PlanMatch, "Unknown"},
		{Reachable, FaceServed, PlanUnknown, "Unknown"},
		{Unreachable, FaceServed, PlanMatch, "Unavailable"},
		{Reachable, FaceNotServed, PlanMatch, "Unavailable"},
		{Reachable, FaceServed, PlanDrift, "Unavailable"},
	}
	for _, tc := range cases {
		if got := FoldAvailability(tc.l1, tc.l2, tc.l3); got != tc.want {
			t.Errorf("Fold(%s,%s,%s) = %s, want %s", tc.l1, tc.l2, tc.l3, got, tc.want)
		}
	}
}

func TestParsePlanRefusesForeignLines(t *testing.T) {
	art, _ := Render(observeInput())
	// 语法外来物:解析拒绝(渲染核从不发射,拒绝即漂移的第一道证据)。
	for _, injection := range []string{
		"sudo rm -rf /\n",
		"listen 0.0.0.0:9999\n",
	} {
		body := art.Body + injection
		if _, err := parsePlan(body); err == nil {
			t.Fatalf("foreign line %q must refuse to parse", injection)
		}
	}
	// 语法合法但语义外来:解析接受(宽松解析纪律:漂移是证据事实,
	// 不是形状 422),L3 重发射 digest 变化判 Drift。
	for _, drift := range []string{
		"bucket extra -> extra\n",
		"grant media EVILACCOUNT s3:PutObject\n",
	} {
		body := art.Body + drift
		parsed, err := parsePlan(body)
		if err != nil {
			t.Fatalf("legal grammar line %q must parse (drift is L3's verdict): %v", drift, err)
		}
		if got := digestOf(observedPlanBody(parsed)); got == art.Digest {
			t.Fatalf("semantically foreign line %q must re-emit to a different digest", drift)
		}
		if r := CompareLoaded(art, body); r.Outcome != PlanDrift {
			t.Fatalf("foreign-but-legal line must fold to Drift, got %+v", r)
		}
	}
}
