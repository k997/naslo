package helper

// 帧编解码与拒绝归一化的单元回归（wire golden 走真 socket，这里钉
// 边界数值与分类函数）。

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestDecodeRequestFrameStrictness(t *testing.T) {
	t.Run("valid envelope passes", func(t *testing.T) {
		req, err := decodeRequestFrame([]byte(`{"v":1,"id":"a","action":"mount.add","payload":{"source":"/dev/x","target":"/mnt/x"}}`))
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if req.ID != "a" || req.Action != ActionMount || len(req.Payload) == 0 {
			t.Fatalf("req = %+v", req)
		}
	})
	t.Run("absent version refused (pointer check, not zero value)", func(t *testing.T) {
		if _, err := decodeRequestFrame([]byte(`{"action":"a","payload":{}}`)); err == nil {
			t.Fatalf("absent v accepted")
		}
	})
	t.Run("wrong version refused", func(t *testing.T) {
		if _, err := decodeRequestFrame([]byte(`{"v":0,"action":"a","payload":{}}`)); err == nil {
			t.Fatalf("v=0 accepted")
		}
	})
	t.Run("empty action refused", func(t *testing.T) {
		if _, err := decodeRequestFrame([]byte(`{"v":1,"action":"","payload":{}}`)); err == nil {
			t.Fatalf("empty action accepted")
		}
	})
	t.Run("empty payload refused", func(t *testing.T) {
		if _, err := decodeRequestFrame([]byte(`{"v":1,"action":"a"}`)); err == nil {
			t.Fatalf("missing payload accepted")
		}
	})
	t.Run("duplicate key refused via jsonx", func(t *testing.T) {
		_, err := decodeRequestFrame([]byte(`{"v":1,"v":1,"action":"a","payload":{}}`))
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("err = %v, want SCHEMA_INVALID", err)
		}
	})
	t.Run("empty document refused", func(t *testing.T) {
		if _, err := decodeRequestFrame([]byte("")); err == nil {
			t.Fatalf("empty document accepted")
		}
	})
}

func TestReadFrameBounds(t *testing.T) {
	pipe := func(frames ...[]byte) net.Conn {
		client, server := net.Pipe()
		go func() {
			for _, f := range frames {
				_, _ = client.Write(f)
			}
			_ = client.Close()
		}()
		t.Cleanup(func() { _ = server.Close() })
		return server
	}

	t.Run("clean EOF between frames", func(t *testing.T) {
		_, err := readFrame(pipe(), 128)
		if !errors.Is(err, io.EOF) {
			t.Fatalf("err = %v, want io.EOF", err)
		}
	})
	t.Run("zero length refused", func(t *testing.T) {
		_, err := readFrame(pipe([]byte{0, 0, 0, 0}), 128)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("err = %v, want SCHEMA_INVALID", err)
		}
	})
	t.Run("over-limit refused", func(t *testing.T) {
		_, err := readFrame(pipe([]byte{0, 0, 1, 0}), 255)
		if err == nil || !strings.Contains(err.Error(), "out of bounds") {
			t.Fatalf("err = %v, want the bounds refusal", err)
		}
	})
	t.Run("exact limit accepted", func(t *testing.T) {
		conn := pipe([]byte{0, 0, 0, 2}, []byte("ok"))
		raw, err := readFrame(conn, 2)
		if err != nil || string(raw) != "ok" {
			t.Fatalf("read = (%q, %v)", raw, err)
		}
	})
	t.Run("short body is an unexpected EOF, not a clean close", func(t *testing.T) {
		conn := pipe([]byte{0, 0, 0, 9}, []byte("short"))
		_, err := readFrame(conn, 128)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("err = %v, want io.ErrUnexpectedEOF", err)
		}
	})
}

func TestRefusalResponseNormalization(t *testing.T) {
	t.Run("typed error keeps code and decision", func(t *testing.T) {
		resp := refusalResponse("id-1", gateRefuse(ReasonTargetNotDirectory, "nope"))
		if resp.ID != "id-1" || resp.OK || resp.Error.Code != CodeHelperGateRefused ||
			resp.Error.Decision != DecisionGateRefused {
			t.Fatalf("resp = %+v", resp)
		}
	})
	t.Run("plain error falls back to INTERNAL", func(t *testing.T) {
		resp := refusalResponse("", errors.New("boom"))
		if resp.Error.Code != errs.CodeInternal || resp.Error.Decision != DecisionInternal {
			t.Fatalf("resp = %+v", resp)
		}
	})
}

func TestResultResponseGolden(t *testing.T) {
	// result 为 RawMessage 直接内嵌；file.write 的成功回执形状钉死。
	resp := resultResponse("r-1", FileWriteResult{Path: "/tmp/f", Bytes: 2})
	if resp.OK != true || resp.ID != "r-1" {
		t.Fatalf("resp = %+v", resp)
	}
	if string(resp.Result) != `{"path":"/tmp/f","bytes":2}` {
		t.Fatalf("result = %s, want the pinned field order", resp.Result)
	}
}

func TestDecisionForMap(t *testing.T) {
	cases := map[errs.Code]string{
		CodeHelperIdentityRefused:   DecisionIdentityRefused,
		CodeActionUnknown:           DecisionActionUnknown,
		CodeHelperGateRefused:       DecisionGateRefused,
		CodeInvocationFailed:        DecisionInvocationFailed,
		CodeInvocationUncertain:     DecisionInvocationUncertain,
		errs.CodeSchemaInvalid:      DecisionProtocolRefused,
		errs.CodeInternal:           DecisionInternal,
		errs.Code("SOMETHING_ELSE"): DecisionInternal, // 未分类码 fail-closed
	}
	for code, want := range cases {
		if got := decisionFor(code); got != want {
			t.Fatalf("decisionFor(%s) = %s, want %s", code, got, want)
		}
	}
}
