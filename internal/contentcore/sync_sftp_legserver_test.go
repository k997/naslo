package contentcore

// sync_sftp_legserver_test.go — 进程内 SSH+SFTP 服务器(naslo-08ceh 生产链
// 钉测的端点替身):真实 SSH 握手、真实宿主钥钉扎、真实 sftp 子系统协商
// ——syncTransportLeg 的 SFTP 分支对它真实拨号,请求逐包记入日志。
//
// 与 syncsftp 包内 wire 层脚本服务器(io.Pipe 直连客户端)的分工:那里钉
// 协议状态机,这里钉「引擎 → syncTransportLeg 委托链 → syncsftp → 真
// SSH → 服务器」的生产装配链路——删除传播的源端存在性重验是否还打开数据
// 流,只有端到端的请求日志能作证(替身层的调用计数钉不到委托链)。
//
// 协议子集:源端读面(REALPATH/STAT/LSTAT/READLINK/OPENDIR/READDIR/
// OPEN/READ/CLOSE)+ 写动词一律 OP_UNSUPPORTED(本钉测的写面在目的端,
// 走本机 fslocal 分支)。可见性三态:visible(枚举与寻址都可见)/
// hidden(仅寻址可见——「扫描漏列、探针在场」的复现形状)/gone。

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// SFTP v3 包类型(与 draft-ietf-secsh-filexfer-02 一致;独立定义:测试
// 替身不 import 被测包的内部符号)。
const (
	legInit     byte = 1
	legVersion  byte = 2
	legOpen     byte = 3
	legClose    byte = 4
	legRead     byte = 5
	legWrite    byte = 6
	legLstat    byte = 7
	legOpendir  byte = 11
	legReaddir  byte = 12
	legRemove   byte = 13
	legMkdir    byte = 14
	legRealpath byte = 16
	legStat     byte = 17
	legRename   byte = 18
	legReadlink byte = 19
	legStatus   byte = 101
	legHandle   byte = 102
	legData     byte = 103
	legName     byte = 104
	legAttrs    byte = 105
)

const (
	legStatusOK         uint32 = 0
	legStatusEOF        uint32 = 1
	legStatusNoSuchFile uint32 = 2
	legStatusFailure    uint32 = 4
	legStatusOpUnsupp   uint32 = 8

	legAttrSize  uint32 = 0x1
	legAttrPerms uint32 = 0x4
	legPermReg   uint32 = 0o100644
)

// legSftpServer 是一个监听 127.0.0.1 的进程内 SFTP 端点:树在 /srv 下,
// 请求逐包记日志。每个 transport 调用一条独立 SSH 连接(与生产 dial-per-
// call 一致),树与日志跨连接共享。
type legSftpServer struct {
	t           *testing.T
	listener    net.Listener
	config      *ssh.ServerConfig
	fingerprint string

	mu    sync.Mutex
	files map[string]string // /srv 下绝对路径 → 内容
	// hiddenFromScan 的路径枚举面不可见、寻址面照常可达(「扫描漏列、
	// 探针在场」的源端复现形状)。
	hiddenFromScan map[string]bool
	// requestLog 是逐包动词日志(按到达序);dataReqs 计数数据面请求
	// (OPEN/READ/WRITE——存在性探针必须零发生)。
	requestLog []string
}

func startLegSftpServer(t *testing.T) *legSftpServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}
	sum := sha256.Sum256(signer.PublicKey().Marshal())
	fp := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
	s := &legSftpServer{
		t:              t,
		files:          map[string]string{},
		hiddenFromScan: map[string]bool{},
		fingerprint:    fp,
	}
	s.config = &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() == "legsync" && string(password) == "leg-sync-password" {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("auth rejected for %q", conn.User())
		},
	}
	s.config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s.listener = listener
	t.Cleanup(func() { _ = listener.Close() })
	go s.acceptLoop()
	return s
}

func (s *legSftpServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return // 监听器已关闭:测试结束
		}
		go s.handleConn(conn)
	}
}

func (s *legSftpServer) handleConn(conn net.Conn) {
	sconn, chans, reqs, err := ssh.NewServerConn(conn, s.config)
	if err != nil {
		return
	}
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, inReq, err := newChan.Accept()
		if err != nil {
			continue
		}
		s.serveSession(ch, inReq)
	}
}

// serveSession 等待 sftp 子系统请求,然后在该通道上跑 SFTP 会话。
func (s *legSftpServer) serveSession(ch ssh.Channel, inReq <-chan *ssh.Request) {
	for req := range inReq {
		if req.Type == "subsystem" && len(req.Payload) >= 4 &&
			string(req.Payload[4:]) == "sftp" {
			req.Reply(true, nil)
			s.serveSFTP(ch)
			return
		}
		if req.WantReply {
			req.Reply(false, nil)
		}
	}
}

// ---------------------------------------------------------------------------
// 树与日志(测试驱动面)
// ---------------------------------------------------------------------------

// port 返回监听端口(端点登记用)。
func (s *legSftpServer) port() int {
	return s.listener.Addr().(*net.TCPAddr).Port
}

// putFile 放置一个可见文件。
func (s *legSftpServer) putFile(rel, content string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["/srv/"+rel] = content
	delete(s.hiddenFromScan, "/srv/"+rel)
}

// hideFile 把文件收进「仅寻址可见」态:枚举漏列、LSTAT/OPEN 照常可达。
func (s *legSftpServer) hideFile(rel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.files["/srv/"+rel]; !ok {
		s.t.Fatalf("hideFile(%s): no such file", rel)
	}
	s.hiddenFromScan["/srv/"+rel] = true
}

// removeFile 让文件彻底缺席(枚举与寻址都不可达)。
func (s *legSftpServer) removeFile(rel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, "/srv/"+rel)
	delete(s.hiddenFromScan, "/srv/"+rel)
}

// resetLog 清空请求日志(按轮断言数据面请求的边界)。
func (s *legSftpServer) resetLog() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requestLog = nil
}

// dataRequests 返回本轮日志里的数据面请求(OPEN/READ/WRITE)。
func (s *legSftpServer) dataRequests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, v := range s.requestLog {
		switch v {
		case "OPEN", "READ", "WRITE":
			out = append(out, v)
		}
	}
	return out
}

// logSnapshot 返回日志副本(失败诊断面)。
func (s *legSftpServer) logSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requestLog...)
}

func (s *legSftpServer) logReq(verb string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requestLog = append(s.requestLog, verb)
}

// ---------------------------------------------------------------------------
// SFTP wire 子集
// ---------------------------------------------------------------------------

type legEnc struct{ buf bytes.Buffer }

func (e *legEnc) u32(v uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	e.buf.Write(b[:])
}

func (e *legEnc) u64(v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	e.buf.Write(b[:])
}

func (e *legEnc) str(s string) {
	e.u32(uint32(len(s)))
	e.buf.WriteString(s)
}

func (e *legEnc) byteVal(b byte) { e.buf.WriteByte(b) }

type legDec struct {
	buf []byte
	off int
}

func (d *legDec) u32() (uint32, error) {
	if len(d.buf)-d.off < 4 {
		return 0, errors.New("leg sftp: truncated u32")
	}
	v := binary.BigEndian.Uint32(d.buf[d.off:])
	d.off += 4
	return v, nil
}

func (d *legDec) u64() (uint64, error) {
	if len(d.buf)-d.off < 8 {
		return 0, errors.New("leg sftp: truncated u64")
	}
	v := binary.BigEndian.Uint64(d.buf[d.off:])
	d.off += 8
	return v, nil
}

func (d *legDec) str() (string, error) {
	n, err := d.u32()
	if err != nil {
		return "", err
	}
	if len(d.buf)-d.off < int(n) {
		return "", errors.New("leg sftp: truncated string")
	}
	s := string(d.buf[d.off : d.off+int(n)])
	d.off += int(n)
	return s, nil
}

func legWriteFrame(w io.Writer, payload []byte) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func legReadFrame(r io.Reader) (byte, []byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > 1<<21 {
		return 0, nil, fmt.Errorf("leg sftp: packet length %d out of bounds", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, nil, err
	}
	return buf[0], buf[1:], nil
}

// legDirHandle 是一个 OPENDIR 句柄的枚举页状态(会话内串行,无需锁)。
type legDirHandle struct {
	path string
	sent bool
}

func (s *legSftpServer) serveSFTP(ch ssh.Channel) {
	typ, _, err := legReadFrame(ch)
	if err != nil || typ != legInit {
		return
	}
	// VERSION:声明围栏双扩展(写面在目的端 fslocal;源端能力探针要的是
	// 真实协商在案的 FencedWrite 事实)。
	var v legEnc
	v.byteVal(legVersion)
	v.u32(3)
	v.str("fsync@openssh.com")
	v.str("1")
	v.str("posix-rename@openssh.com")
	v.str("1")
	if err := legWriteFrame(ch, v.buf.Bytes()); err != nil {
		return
	}

	handles := map[string]*legDirHandle{}
	fileHandles := map[string]string{} // handle → path
	for {
		typ, payload, err := legReadFrame(ch)
		if err != nil {
			return
		}
		d := &legDec{buf: payload}
		id, err := d.u32()
		if err != nil {
			return
		}
		switch typ {
		case legRealpath:
			path, err := d.str()
			if err != nil {
				return
			}
			s.logReq("REALPATH")
			s.replyName(ch, id, path)
		case legStat, legLstat:
			path, err := d.str()
			if err != nil {
				return
			}
			if typ == legStat {
				s.logReq("STAT")
			} else {
				s.logReq("LSTAT")
			}
			s.mu.Lock()
			content, ok := s.files[path]
			s.mu.Unlock()
			if !ok {
				s.replyStatus(ch, id, legStatusNoSuchFile, "no such file")
				continue
			}
			s.replyAttrs(ch, id, uint64(len(content)))
		case legReadlink:
			if _, err := d.str(); err != nil {
				return
			}
			s.logReq("READLINK")
			s.replyStatus(ch, id, legStatusFailure, "not a symlink")
		case legOpendir:
			path, err := d.str()
			if err != nil {
				return
			}
			s.logReq("OPENDIR")
			if path != "/srv" {
				s.replyStatus(ch, id, legStatusNoSuchFile, "no such directory")
				continue
			}
			name := fmt.Sprintf("dir-%d", id)
			handles[name] = &legDirHandle{path: path}
			s.replyHandle(ch, id, name)
		case legReaddir:
			name, err := d.str()
			if err != nil {
				return
			}
			s.logReq("READDIR")
			h, ok := handles[name]
			if !ok {
				s.replyStatus(ch, id, legStatusFailure, "bad handle")
				continue
			}
			if h.sent {
				s.replyStatus(ch, id, legStatusEOF, "end of directory")
				continue
			}
			h.sent = true
			// 单把锁下取同一快照:先收本页条目,再编码。
			s.mu.Lock()
			type legEntry struct {
				rel     string
				content string
			}
			var entries []legEntry
			for p, content := range s.files {
				trimmed := strings.TrimPrefix(p, "/srv/")
				if !strings.HasPrefix(p, "/srv/") || strings.Contains(trimmed, "/") {
					continue
				}
				if s.hiddenFromScan[p] {
					continue
				}
				entries = append(entries, legEntry{rel: trimmed, content: content})
			}
			s.mu.Unlock()
			var page legEnc
			page.u32(uint32(len(entries)))
			for _, e := range entries {
				page.str(e.rel)
				page.str("")
				page.u32(legAttrSize | legAttrPerms)
				page.u64(uint64(len(e.content)))
				page.u32(legPermReg)
			}
			var e legEnc
			e.byteVal(legName)
			e.u32(id)
			e.buf.Write(page.buf.Bytes())
			if err := legWriteFrame(ch, e.buf.Bytes()); err != nil {
				return
			}
		case legOpen:
			path, err := d.str()
			if err != nil {
				return
			}
			pflags, err := d.u32()
			if err != nil {
				return
			}
			s.logReq("OPEN")
			if pflags&0x1 == 0 {
				s.replyStatus(ch, id, legStatusOpUnsupp, "only read opens are supported")
				continue
			}
			s.mu.Lock()
			_, ok := s.files[path]
			s.mu.Unlock()
			if !ok {
				s.replyStatus(ch, id, legStatusNoSuchFile, "no such file")
				continue
			}
			hname := fmt.Sprintf("file-%d", id)
			fileHandles[hname] = path
			s.replyHandle(ch, id, hname)
		case legRead:
			name, err := d.str()
			if err != nil {
				return
			}
			off, err := d.u64()
			if err != nil {
				return
			}
			want, err := d.u32()
			if err != nil {
				return
			}
			s.logReq("READ")
			s.mu.Lock()
			path, ok := fileHandles[name]
			var content string
			if ok {
				content = s.files[path]
			}
			s.mu.Unlock()
			if !ok {
				s.replyStatus(ch, id, legStatusFailure, "bad handle")
				continue
			}
			if off >= uint64(len(content)) {
				s.replyStatus(ch, id, legStatusEOF, "end of file")
				continue
			}
			end := uint64(len(content))
			if off+uint64(want) < end {
				end = off + uint64(want)
			}
			var e legEnc
			e.byteVal(legData)
			e.u32(id)
			e.str(content[off:end])
			if err := legWriteFrame(ch, e.buf.Bytes()); err != nil {
				return
			}
		case legClose:
			name, err := d.str()
			if err != nil {
				return
			}
			s.logReq("CLOSE")
			delete(handles, name)
			delete(fileHandles, name)
			s.replyStatus(ch, id, legStatusOK, "")
		case legWrite, legRemove, legMkdir, legRename:
			s.logReq("WRITE-CLASS")
			s.replyStatus(ch, id, legStatusOpUnsupp, "scripted source endpoint: writes unsupported")
		default:
			s.logReq("OTHER")
			s.replyStatus(ch, id, legStatusOpUnsupp, "unsupported request")
		}
	}
}

func (s *legSftpServer) replyStatus(ch ssh.Channel, id, code uint32, msg string) {
	var e legEnc
	e.byteVal(legStatus)
	e.u32(id)
	e.u32(code)
	e.str(msg)
	e.str("")
	_ = legWriteFrame(ch, e.buf.Bytes())
}

func (s *legSftpServer) replyAttrs(ch ssh.Channel, id uint32, size uint64) {
	var e legEnc
	e.byteVal(legAttrs)
	e.u32(id)
	e.u32(legAttrSize | legAttrPerms)
	e.u64(size)
	e.u32(legPermReg)
	_ = legWriteFrame(ch, e.buf.Bytes())
}

func (s *legSftpServer) replyHandle(ch ssh.Channel, id uint32, handle string) {
	var e legEnc
	e.byteVal(legHandle)
	e.u32(id)
	e.str(handle)
	_ = legWriteFrame(ch, e.buf.Bytes())
}

// replyName 应答 NAME 包(count=1 的单名形态;attrs 段缺席)。
func (s *legSftpServer) replyName(ch ssh.Channel, id uint32, filename string) {
	var e legEnc
	e.byteVal(legName)
	e.u32(id)
	e.u32(1)
	e.str(filename)
	e.str("")
	e.u32(0)
	_ = legWriteFrame(ch, e.buf.Bytes())
}
