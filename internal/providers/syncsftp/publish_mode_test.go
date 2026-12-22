package syncsftp

// publish_mode_test.go — 发布对象的远端权限位现状基线钉测(naslo-0jac8②)。
//
// 票面事实:transport 的写面不迁移源权限位——OPEN 恒发空 attrs
// (wire.go open 的 e.u32(0))、暂存创建不指定 perms、发布只是 rename,
// 暂存权限即最终权限。OpenSSH 对「CREATE 不带 perms」走 open(2) 的
// 默认模式 0666 &^ umask(典型 umask 022 → 0644),因此源端 0600 文件在
// 远端是 0644(组/全局可读)。
//
// 工程纪律 9:远端最终 mode 是服务端实现行为,不能凭文档想象。本轮
// (naslo-0jac8②)不做真实 SFTP 服务器竖切,处置是「现状钉死+边界登记」:
// 在 wire 层脚本服务器上把客户端实际发出的请求形状与 OpenSSH CREATE
// 语义下的结果钉成基线——客户端确实不发 perms、发布对象的 mode 就是
// 服务端默认(本脚本建模 umask=022 → 0644),任何未来的权限改动必须
// 显式改写本测试,不能悄悄漂移。
//
// 产品语义「不迁移权限位」是已确认裁决:本测试不主张 0600,只登记
// 边界。若未来要钉 0600,需要在产品层显式决策(见票 notes)。
//
// 脚本服务器的 CREATE 语义按 OpenSSH 建模:attrs 无 perms 时应用
// 0666 &^ umask;带 perms 时应用给定值 & 0777。STAT 回读建模后的 mode,
// rename 把 mode 随对象一起搬(与 POSIX rename(2) 一致)。

import (
	"context"
	"io"
	"strings"
	"testing"

	domainsync "naslo/internal/domain/sync"
)

// fakePermServer 在 fakeWriteServer 的 wire 子集上补权限位建模:OPEN 的
// attrs 被记录并用于服务端默认 mode 计算,STAT 回读记录的 mode,rename
// 与 posix-rename 把 mode 随对象搬迁。
type fakePermServer struct {
	fakeWriteServer
	// umask 是脚本服务端的进程 umask(OpenSSH 无 perms CREATE 的默认
	// 模式 = 0666 &^ umask)。
	umask uint32
	// modes 是对象路径 → 权限位(只存低 12 位;类型位由 STAT 统一补
	// 常规文件)。
	modes map[string]uint32
	// createAttrs 记录每次 Creat OPEN 客户端发来的 attrs(权限位现状的
	// 线上证据:客户端当前恒发空 attrs)。
	createAttrs map[string]attrs
}

func startFakePermServer(t *testing.T, srv *fakePermServer) *sftpClient {
	t.Helper()
	reqR, clientW := io.Pipe()
	clientR, respW := io.Pipe()
	t.Cleanup(func() { _ = clientW.Close() })
	go func() {
		defer func() { _ = reqR.Close() }()
		defer func() { _ = respW.Close() }()
		for {
			typ, payload, err := readFrame(reqR)
			if err != nil {
				return
			}
			d := &sfpDec{buf: payload}
			id, err := d.u32()
			if err != nil {
				return
			}
			if !srv.answer(typ, id, d, respW) {
				return
			}
		}
	}()
	return &sftpClient{stdin: clientW, stdout: clientR, extensions: map[string]string{}}
}

func (s *fakePermServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpOpen:
		return s.answerPermOpen(id, d, w)
	case fxpStat, fxpLstat:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		content, present := s.files[path]
		perm, hasPerm := s.modes[path]
		s.mu.Unlock()
		if !present {
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		if !hasPerm {
			perm = permRegular & 0o7777
		}
		var e sfpEnc
		e.byteVal(fxpAttrs)
		e.u32(id)
		e.u32(attrSize | attrPerms)
		e.u64(uint64(len(content)))
		e.u32(0o100000 | perm)
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpRename:
		oldPath, err := d.str()
		if err != nil {
			return false
		}
		newPath, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		content, srcOK := s.files[oldPath]
		perm, hasPerm := s.modes[oldPath]
		if !srcOK {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		if _, occupied := s.files[newPath]; occupied {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusFailure, "target exists")
		}
		delete(s.files, oldPath)
		s.files[newPath] = content
		delete(s.modes, oldPath)
		if hasPerm {
			s.modes[newPath] = perm
		}
		s.mu.Unlock()
		return s.writeStatus(w, id, statusOK, "")
	case fxpExtended:
		ext, err := d.str()
		if err != nil {
			return false
		}
		switch ext {
		case extFsync:
			if _, err := d.str(); err != nil { // handle
				return false
			}
			return s.writeStatus(w, id, statusOK, "")
		case extPosixRename:
		default:
			return s.writeStatus(w, id, statusOpUnsupp, "scripted server: unsupported extension")
		}
		oldPath, err := d.str()
		if err != nil {
			return false
		}
		newPath, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		content, srcOK := s.files[oldPath]
		perm, hasPerm := s.modes[oldPath]
		if !srcOK {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		delete(s.files, oldPath)
		s.files[newPath] = content
		delete(s.modes, oldPath)
		if hasPerm {
			s.modes[newPath] = perm
		}
		s.mu.Unlock()
		return s.writeStatus(w, id, statusOK, "")
	}
	return s.fakeWriteServer.answer(typ, id, d, w)
}

// answerPermOpen 处理 OPEN:解析并记录 attrs,按 OpenSSH 语义把默认/给定
// 权限写进对象 mode。EXCL 已存在确定性失败(与既有脚本服务器一致)。
func (s *fakePermServer) answerPermOpen(id uint32, d *sfpDec, w io.Writer) bool {
	path, err := d.str()
	if err != nil {
		return false
	}
	pflags, err := d.u32()
	if err != nil {
		return false
	}
	req, err := d.attrs()
	if err != nil {
		return false
	}
	if pflags&pflagsCreat != 0 {
		s.mu.Lock()
		_, present := s.files[path]
		if present && pflags&pflagsExcl != 0 {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusFailure, "file exists (excl create)")
		}
		// OpenSSH CREATE 语义:无 perms → 0666 &^ umask;有 perms → 给定值。
		perm := uint32(0o666) &^ s.umask
		if req.HasPerms {
			perm = req.Perms & 0o7777
		}
		if s.modes == nil {
			s.modes = map[string]uint32{}
		}
		if s.createAttrs == nil {
			s.createAttrs = map[string]attrs{}
		}
		s.files[path] = ""
		s.modes[path] = perm
		s.createAttrs[path] = req
		s.mu.Unlock()
		var e sfpEnc
		e.byteVal(fxpHandle)
		e.u32(id)
		e.str("file:" + path)
		return writeFrame(w, e.buf.Bytes()) == nil
	}
	s.mu.Lock()
	_, present := s.files[path]
	s.mu.Unlock()
	if !present {
		return s.writeStatus(w, id, statusNoSuchFile, "no such file")
	}
	var e sfpEnc
	e.byteVal(fxpHandle)
	e.u32(id)
	e.str("file:" + path)
	return writeFrame(w, e.buf.Bytes()) == nil
}

// mode 读回脚本服务器树里一个对象的权限位。
func (s *fakePermServer) mode(path string) (uint32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	perm, ok := s.modes[path]
	return perm, ok
}

// TestPublishAppliesServerDefaultModeNotSourcePerms(现状基线,naslo-0jac8②):
// 钉死「不迁移权限位」的线上形状与结果。
//
//	腿 1(WriteNoReplace 同原语):stageToTemp 的 CREATE OPEN attrs 为空
//	     (flags=0,无 perms);服务端按 0666&^umask 建出 0644;经典 RENAME
//	     发布后最终 mode 仍是 0644(rename 搬 mode,不重算)。
//	腿 2(WriteConditionalReplace 状态机):同一条发布链在 posix-rename
//	     下结论相同——暂存权限即最终权限。
//
// 客户端若未来改成发 perms 或补 SETSTAT,createAttrs/flags 或服务端
// 不支持状态会先红——本测试是「产品不迁移权限位」的显式基线,改动它
// 必须是产品层决策。
func TestPublishAppliesServerDefaultModeNotSourcePerms(t *testing.T) {
	const umask = uint32(0o022)
	const wantMode = uint32(0o644) // 0666 &^ 022,OpenSSH 无 perms CREATE 的典型结果

	// 腿 1:stageToTemp + 经典 RENAME(WriteNoReplace 的两个原语)。
	srv1 := &fakePermServer{
		fakeWriteServer: fakeWriteServer{fakeDeleteServer: fakeDeleteServer{files: map[string]string{}}},
		umask:           umask,
	}
	client1 := startFakePermServer(t, srv1)
	// 持久纪律门:stageToTemp 的 fsync 要求扩展已协商。
	client1.extensions[extFsync] = "1"
	tmp, _, count, err := stageToTemp(context.Background(), client1, "/dst",
		domainsync.SourceContent{Content: strings.NewReader("private-bytes")})
	if err != nil {
		t.Fatalf("stageToTemp: %v", err)
	}
	if count != int64(len("private-bytes")) {
		t.Fatalf("staged %d bytes, want %d", count, len("private-bytes"))
	}
	req, ok := srv1.createAttrs[tmp]
	if !ok {
		t.Fatalf("the staging CREATE must be recorded at %s, got %v", tmp, srv1.createAttrs)
	}
	if req.HasPerms || req.Perms != 0 {
		t.Fatalf("the staging CREATE carried perms %+v, want empty attrs (transport never migrates permission bits)", req)
	}
	if got, _ := srv1.mode(tmp); got != wantMode {
		t.Fatalf("staging mode = %04o, want %04o (OpenSSH create-without-perms default 0666&^umask)", got, wantMode)
	}
	if err := client1.rename(tmp, "/dst/private.txt"); err != nil {
		t.Fatalf("rename publish: %v", err)
	}
	if got, ok := srv1.mode("/dst/private.txt"); !ok || got != wantMode {
		t.Fatalf("published mode = %04o (ok=%v), want %04o: rename carries the staging mode, it is not recomputed", got, ok, wantMode)
	}
	if _, ok := srv1.mode(tmp); ok {
		t.Fatalf("staging path %s must not retain a mode entry after rename", tmp)
	}

	// 腿 2:条件替换状态机(暂存 → 围栏 → posix-rename 发布)。
	srv2 := &fakePermServer{
		fakeWriteServer: fakeWriteServer{fakeDeleteServer: fakeDeleteServer{
			files: map[string]string{"/dst/race.txt": "authorized-bytes"},
		}},
		umask: umask,
	}
	srv2.modes = map[string]uint32{"/dst/race.txt": 0o600} // 目的端旧对象 0600:不迁移源权限也不继承旧权限
	client2 := startFakePermServer(t, srv2)
	client2.extensions[extFsync] = "1"
	client2.extensions[extPosixRename] = "1"
	tr := &Transport{endpoints: Registry{}}
	var out domainsync.DestWriteResult
	err = tr.writeConditionalFenced(context.Background(), client2, "/dst", "", "race.txt",
		shaToken("authorized-bytes"), domainsync.SourceContent{Content: strings.NewReader("private-bytes")}, &out)
	if err != nil {
		t.Fatalf("writeConditionalFenced: %v", err)
	}
	if got, ok := srv2.mode("/dst/race.txt"); !ok || got != wantMode {
		t.Fatalf("conditional-replace published mode = %04o (ok=%v), want %04o: the staging mode is final, neither the source perms nor the replaced object's old mode carry over",
			got, ok, wantMode)
	}
}
