package s3gateway

// vertical_tls_test.go — TLS 竖切自动化(naslo-ppx;lim.5 手工实钉 doc.go
// 记录腿的自动化:「--cert/--key 网关级;自签证书下 health 经 https 应答
// 200;明文打 TLS 端口无应答;自签时探测客户端显式跳过核验(探测配置,
// 装配声明)」)。隔离 VersityGW 真容器 + 自签证书 fixture(stdlib 生成,
// 零新依赖),逐腿钉死:
//
//	https + TLSInsecure=true  → health 200 / SigV4 ListBuckets / 授权收敛
//	                           + 三链观察 Available(生产客户端形状)
//	明文 http 打 TLS 端口      → 无 HTTP 交换(确证负,手工 curl 000 的
//	                           自动等价腿)
//	https + 证书核验开启       → 自签被拒(x509);观察面如实 Unknown
//	                           ——不可观察 ≠ 健康,跳过核验是装配的显式
//	                           声明,不是观察面的默认
//
// docker/镜像缺席的宿主显式 skip(与 vertical_docker_test.go 同门槛姿势)。

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// selfSignedCertFixture 生成一张自签服务器证书(ECDSA P-256,SAN =
// 127.0.0.1 + localhost;测试 fixture,24h 有效)。返回 PEM 路径。
func selfSignedCertFixture(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "naslo-s3gw-vertical"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	certOut := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDer, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyOut := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDer})
	if err := os.WriteFile(certPath, certOut, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyOut, 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

// startTLSGateway 起一个 TLS 真容器实例(vertical_docker_test.go 的
// startVerticalGateway 同款编排,plan 携带网关级 TLS 声明)。
func startTLSGateway(t *testing.T) *verticalGateway {
	t.Helper()
	root := t.TempDir()
	gwRoot := filepath.Join(root, "gwroot")
	iamDir := filepath.Join(root, "iam")
	tlsDir := filepath.Join(root, "tls")
	share := filepath.Join(gwRoot, "media")
	docs := filepath.Join(gwRoot, "docs")
	for _, d := range []string{gwRoot, iamDir, tlsDir, share, docs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	selfSignedCertFixture(t, tlsDir)

	in := RenderInput{
		InstanceUID:   testInstanceUID,
		Endpoint:      Endpoint{Address: "0.0.0.0", Port: 7070, Trusted: true},
		AdminEndpoint: &Endpoint{Address: "0.0.0.0", Port: 7071, Trusted: true},
		Region:        "us-east-1",
		RootPath:      "/data/root",
		IamDir:        "/data/iam",
		HealthPath:    "/health",
		Metadata:      MetadataXattr,
		TLS:           TLS{CertPath: "/data/tls/cert.pem", KeyPath: "/data/tls/key.pem"},
		Buckets: []BucketSpec{
			{Name: "media", DirName: "media", Grants: []Grant{
				{Account: verticalUserAK, Actions: []string{"s3:GetObject", "s3:ListBucket"}},
			}},
			{Name: "docs", DirName: "docs"},
		},
	}
	gwArgs, err := GatewayArgs(in)
	if err != nil {
		t.Fatalf("build gateway argv: %v", err)
	}
	// 端口占位到交接 + 抢占有界重试(vertical_docker_test.go 同款,
	// naslo-iqp6)。
	port, adminPort, name := runGatewayContainer(t,
		func(p, ap int) (string, []string) {
			n := "s3gw-vertical-tls-" + fmt.Sprint(p)
			args := []string{
				"run", "-d", "--name", n,
				"-u", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
				"-p", fmt.Sprintf("127.0.0.1:%d:7070", p),
				"-p", fmt.Sprintf("127.0.0.1:%d:7071", ap),
				"-v", gwRoot + ":/data/root",
				"-v", iamDir + ":/data/iam",
				"-v", tlsDir + ":/data/tls",
				"-e", "ROOT_ACCESS_KEY_ID=" + verticalRootAK,
				"-e", "ROOT_SECRET_ACCESS_KEY=" + verticalRootSK,
				verticalImage,
			}
			args = append(args, gwArgs...)
			return n, args
		})
	gw := &verticalGateway{
		name:     name,
		base:     fmt.Sprintf("https://127.0.0.1:%d", port),
		adminURL: fmt.Sprintf("http://127.0.0.1:%d", adminPort),
		port:     port, root: gwRoot, shareDir: share, plan: in,
	}
	// 就绪等待:TCP 可建立 + 一次 TLS 握手完成(竖切实钉:TLS 监听器先于
	// 握手服务就绪接受 TCP——裸 TCP 探针会把未就绪读成就绪)——这只证明
	// S3(TLS)面;admin CLI 腿(create-user)拨的是容器内 127.0.0.1:7071,
	// 必须单独取证据:同一 exec 形状的 list-users 退出 0(naslo-wsh3 实红:
	// 宿主侧映射端口由 docker-proxy 持有,S3 面就绪后 admin listener 仍可能
	// 未起,create-user connection refused)。
	deadline := time.Now().Add(30 * time.Second)
	for {
		if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
			tconn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
			if herr := tconn.Handshake(); herr == nil {
				tconn.Close()
				if code, _ := runVersitygwAdmin(name, "list-users"); code == 0 {
					return gw
				}
			} else {
				tconn.Close()
			}
		}
		if time.Now().After(deadline) {
			ps, _ := exec.Command("docker", "ps", "-a", "--filter", "name="+name,
				"--format", "{{.Names}} {{.Status}} {{.Ports}}").CombinedOutput()
			logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Fatalf("tls gateway did not answer within the readiness window: ps=%s logs=%s",
				bytes.TrimSpace(ps), bytes.TrimSpace(logs))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestVerticalRealGatewayTLSFace(t *testing.T) {
	dockerAvailable(t)
	gw := startTLSGateway(t)
	ctx := context.Background()

	// 生产客户端形状:自签网关的探测通道显式跳过核验(装配声明,doc.go
	// 在册)。health 200 = L1 正面(手工实钉腿 1 的自动化)。
	client := NewClient(gw.base, verticalRootAK, verticalRootSK, "us-east-1", true)
	if err := client.Health(ctx, "/health"); err != nil {
		t.Fatalf("health over https with the declared insecure probe must answer 200: %v", err)
	}

	// SigV4 协议面过 TLS:ListBuckets 真应答(根下 media/docs 两个 bucket)。
	buckets, err := client.ListBuckets(ctx)
	if err != nil {
		t.Fatalf("ListBuckets over tls: %v", err)
	}
	var names []string
	for _, b := range buckets {
		names = append(names, b.Name)
	}
	if strings.Join(names, ",") != "docs,media" {
		t.Fatalf("ListBuckets = %v, want [docs media]", names)
	}

	// 明文打 TLS 端口:无 HTTP 交换(手工「curl 000」腿的自动化等价;
	// 错误形态归传输层,不逐字钉)。
	plain := NewClient(fmt.Sprintf("http://127.0.0.1:%d", gw.port), verticalRootAK, verticalRootSK, "us-east-1", false)
	if err := plain.Health(ctx, "/health"); err == nil {
		t.Fatal("a plaintext request against the tls port must not complete an http exchange")
	} else {
		t.Logf("plaintext-against-tls refused as expected: %v", err)
	}

	// 证书核验开启(跳过核验缺席):自签被拒;L1/L2 如实 Unknown——不可
	// 观察 ≠ 健康,跳过核验是显式声明而不是观察面默认。
	verifying := NewClient(gw.base, verticalRootAK, verticalRootSK, "us-east-1", false)
	if err := verifying.Health(ctx, "/health"); err == nil {
		t.Fatal("a verifying client must refuse the self-signed certificate")
	} else if !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("verifying client err = %v, want an x509 certificate failure", err)
	}
	art, err := Render(gw.plan)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: gw.base, health: "/health"}
	obsVerified, err := Observe(ctx, verifying, live, gw.plan, ProbeCredentials{
		AccessKey: verticalRootAK, SecretKey: verticalRootSK,
	})
	if err != nil {
		t.Fatalf("observe with a verifying probe: %v", err)
	}
	if obsVerified.Availability != "Unknown" || obsVerified.Reachability.Outcome != L1Unknown {
		t.Fatalf("self-signed face under a verifying probe must observe Unknown (unobservable is not healthy), got %+v", obsVerified)
	}

	// 主体供给:media 的 grant 引用的 access key 必须在网关 IAM 在册
	// (admin CLI 实机接口;与数据面竖切同款)。
	code, out := versitygwInContainer(t, gw, "create-user",
		"--access", verticalUserAK, "--secret", verticalUserSK,
		"--role", "user", "--user-id", "1000", "--group-id", "1000")
	if code != 0 {
		t.Fatalf("admin create-user: exit=%d out=%s", code, out)
	}

	// 授权收敛(生产,over TLS)→ 三链观察 Available:ro 集 policy 字节
	// 比对全等,docs 声明缺席。
	if err := ApplyAuthorization(ctx, client, gw.plan); err != nil {
		t.Fatalf("apply authorization over tls: %v", err)
	}
	obs, err := Observe(ctx, client, live, gw.plan, ProbeCredentials{
		AccessKey: verticalRootAK, SecretKey: verticalRootSK, TLSInsecure: true,
	})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Availability != "Available" || obs.Face.Outcome != FaceServed || obs.Plan.Outcome != PlanMatch {
		t.Fatalf("the tls gateway must observe Available/Served/Match, got %+v", obs)
	}
	for _, p := range obs.Face.Probes {
		if p.Bucket == "media" && p.PolicyMatch != PolicyEqual {
			t.Fatalf("media policy must equal the plan bytes over tls, got %+v", p)
		}
		if p.Bucket == "docs" && p.PolicyMatch != PolicyAbsentDeclared {
			t.Fatalf("docs must carry the declared absence, got %+v", p)
		}
	}

	// 优雅停机 → https 端口 refused(HOST-010 完成证明)。
	if out, err := exec.Command("docker", "rm", "-f", gw.name).CombinedOutput(); err != nil {
		t.Fatalf("stop gateway: %v: %s", err, bytes.TrimSpace(out))
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", gw.port), time.Second)
		if err != nil {
			if !strings.Contains(err.Error(), "refused") {
				t.Fatalf("post-stop dial = %v, want connection refused", err)
			}
			break
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("the tls port still answers after the gateway stopped")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
