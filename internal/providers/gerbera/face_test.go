package gerbera

// 门面探测钉测(httptest 替身;真容器腿在 vertical_test.go):三态结局
// 与身份核对。线形状(路径 /upnp/description.xml、friendlyName/UDN 字段)
// 按真机样本钉死。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
)

const testUDN = "uuid:20291a5a-4b15-d66a-5751-8ba7d904b88c"

func faceDescriptionXML(name, udn string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <device>
    <deviceType>urn:schemas-upnp-org:device:MediaServer:1</deviceType>
    <friendlyName>%s</friendlyName>
    <UDN>%s</UDN>
  </device>
</root>`, name, udn)
}

func TestProbeFaceArms(t *testing.T) {
	ctx := context.Background()

	// Served:声明身份一致。
	mux := http.NewServeMux()
	mux.HandleFunc("/upnp/description.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(faceDescriptionXML("naslo-media", testUDN)))
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	p, err := ProbeFace(ctx, "127.0.0.1", port, "naslo-media", testUDN)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if p.Outcome != FaceServed {
		t.Fatalf("a matching face must be Served, got %+v", p)
	}

	// 身份不符(端口在讲别的实例):确证负。
	p, err = ProbeFace(ctx, "127.0.0.1", port, "naslo-media", "uuid:other")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if p.Outcome != FaceNotServed || !strings.Contains(p.Detail, "different instance") {
		t.Fatalf("an identity mismatch must be NotServed, got %+v", p)
	}

	// 连接拒绝(无监听者):确证负。
	p, err = ProbeFace(ctx, "127.0.0.1", freePort(t), "naslo-media", testUDN)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if p.Outcome != FaceNotServed || !strings.Contains(p.Detail, "refused") {
		t.Fatalf("a refused dial must be NotServed, got %+v", p)
	}

	// 端口上不是 DLNA 面(无 friendlyName/UDN):确证负。
	mux2 := http.NewServeMux()
	mux2.HandleFunc("/upnp/description.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>some other service</html>"))
	})
	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv2 := &http.Server{Handler: mux2}
	go srv2.Serve(ln2)
	defer srv2.Close()

	p, err = ProbeFace(ctx, "127.0.0.1", ln2.Addr().(*net.TCPAddr).Port, "naslo-media", testUDN)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if p.Outcome != FaceNotServed || !strings.Contains(p.Detail, "serves something else") {
		t.Fatalf("a foreign face must be NotServed, got %+v", p)
	}

	// 输入形状:端口越界 422。
	if _, err := ProbeFace(ctx, "127.0.0.1", 70000, "x", "y"); err == nil {
		t.Fatal("an out-of-range port must be refused")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}
