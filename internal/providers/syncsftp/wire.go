package syncsftp

// SFTP v3 线协议客户端(draft-ietf-secsh-filexfer-02 的所需子集)。
// 手写协议层的原因:go.mod 禁改,而 x/crypto 只提供 ssh 传输,SFTP
// 子系统是独立的二进制包协议——所需操作(REALPATH/STAT/OPENDIR/
// READDIR/OPEN/READ/WRITE/CLOSE/MKDIR/REMOVE/RENAME + fsync/posix-rename
// 扩展)是一个窄子集。协议行为(扩展协商、EXCL 已存在、RENAME 已存在
// 目标、posix-rename 语义、EOF 分页)按工程纪律 9 以真实 sshd 容器竖切
// 钉死,不凭文档。

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

// SFTP v3 包类型。
const (
	fxpInit          byte = 1
	fxpVersion       byte = 2
	fxpOpen          byte = 3
	fxpClose         byte = 4
	fxpRead          byte = 5
	fxpWrite         byte = 6
	fxpLstat         byte = 7
	fxpOpendir       byte = 11
	fxpReaddir       byte = 12
	fxpRemove        byte = 13
	fxpMkdir         byte = 14
	fxpRealpath      byte = 16
	fxpStat          byte = 17
	fxpRename        byte = 18
	fxpReadlink      byte = 19
	fxpSymlink       byte = 20
	fxpStatus        byte = 101
	fxpHandle        byte = 102
	fxpData          byte = 103
	fxpName          byte = 104
	fxpAttrs         byte = 105
	fxpExtended      byte = 200
	fxpExtendedReply byte = 201
)

// OPEN 的 pflags 位。
const (
	pflagsRead  uint32 = 0x1
	pflagsWrite uint32 = 0x2
	pflagsCreat uint32 = 0x8
	pflagsTrunc uint32 = 0x10
	pflagsExcl  uint32 = 0x20
)

// v3 ATTRS 标志位。
const (
	attrSize      uint32 = 0x1
	attrUidgid    uint32 = 0x2
	attrPerms     uint32 = 0x4
	attrAcmodtime uint32 = 0x8
	attrExtended  uint32 = 0x80000000
)

// POSIX st_mode 类型位(v3 perms 字段的高 4 位)。
const modeTypeMask uint32 = 0xF000

// STATUS 码。
const (
	statusOK         uint32 = 0
	statusEOF        uint32 = 1
	statusNoSuchFile uint32 = 2
	statusPermDenied uint32 = 3
	statusFailure    uint32 = 4
	statusOpUnsupp   uint32 = 8
)

// 扩展名(OpenSSH 家族;sftpgo 实现同名扩展——真实协商结果以探针观察
// 为准,静态缺席按能力缺失处置,绝不假设)。
const (
	extFsync       = "fsync@openssh.com"
	extPosixRename = "posix-rename@openssh.com"
)

const (
	sftpV3       = 3
	maxPacketLen = 1 << 21 // 2MiB:readdir 页与状态包的硬上限(防御性)
	readChunk    = 32768   // READ 请求粒度(各家服务器的安全公共值)
	writeChunk   = 32768   // WRITE 请求粒度
)

// attrs 是一次 STAT/READDIR 观察到的文件事实(v3 可解码子集)。
type attrs struct {
	Size     uint64
	Perms    uint32
	HasSize  bool
	HasPerms bool
}

func (a *attrs) isDir() bool     { return a.HasPerms && a.Perms&modeTypeMask == 0x4000 }
func (a *attrs) isRegular() bool { return a.HasPerms && a.Perms&modeTypeMask == 0x8000 }
func (a *attrs) isSymlink() bool { return a.HasPerms && a.Perms&modeTypeMask == 0xA000 }

// name 是一条 READDIR 条目。
type name struct {
	Filename string
	Attrs    attrs
}

// errSFTPNoSuchFile 是 NO_SUCH_FILE 的 sentinel(调用面映射为域 typed
// 缺失词)。errors.Is 兼容。
var errSFTPNoSuchFile = errors.New("sftp: no such file")

// statusErr 把 STATUS 码翻译成 typed 错误。已知码有稳定词;未知码保持
// 服务端原词,不为调用点发明新词。
func statusErr(code uint32, msg string) error {
	switch code {
	case statusOK:
		return nil
	case statusEOF:
		return io.EOF
	case statusNoSuchFile:
		return fmt.Errorf("%w: %s", errSFTPNoSuchFile, msg)
	case statusPermDenied:
		return errs.E(errs.CodePermissionDenied, "sftp: permission denied: "+msg)
	case statusOpUnsupp:
		return errs.E(errs.CodeUnsupported, "sftp: operation unsupported by server: "+msg)
	default:
		return errs.E(errs.CodeInternal, fmt.Sprintf("sftp: server status %d: %s", code, msg))
	}
}

// ---------------------------------------------------------------------------
// 包编码
// ---------------------------------------------------------------------------

type sfpEnc struct{ buf bytes.Buffer }

func (e *sfpEnc) u32(v uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	e.buf.Write(b[:])
}

func (e *sfpEnc) u64(v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	e.buf.Write(b[:])
}

func (e *sfpEnc) str(s string) {
	e.u32(uint32(len(s)))
	e.buf.WriteString(s)
}

func (e *sfpEnc) byteVal(b byte) { e.buf.WriteByte(b) }

type sfpDec struct {
	buf []byte
	off int
}

func (d *sfpDec) u32() (uint32, error) {
	if len(d.buf)-d.off < 4 {
		return 0, errors.New("sftp: truncated packet (u32)")
	}
	v := binary.BigEndian.Uint32(d.buf[d.off:])
	d.off += 4
	return v, nil
}

func (d *sfpDec) u64() (uint64, error) {
	if len(d.buf)-d.off < 8 {
		return 0, errors.New("sftp: truncated packet (u64)")
	}
	v := binary.BigEndian.Uint64(d.buf[d.off:])
	d.off += 8
	return v, nil
}

func (d *sfpDec) str() (string, error) {
	n, err := d.u32()
	if err != nil {
		return "", err
	}
	if uint64(len(d.buf)-d.off) < uint64(n) {
		return "", errors.New("sftp: truncated packet (string)")
	}
	s := string(d.buf[d.off : d.off+int(n)])
	d.off += int(n)
	return s, nil
}

func (d *sfpDec) skipStr() error { _, err := d.str(); return err }

func (d *sfpDec) attrs() (attrs, error) {
	var a attrs
	flags, err := d.u32()
	if err != nil {
		return a, err
	}
	if flags&attrSize != 0 {
		if a.Size, err = d.u64(); err != nil {
			return a, err
		}
		a.HasSize = true
	}
	if flags&attrUidgid != 0 {
		if _, err = d.u32(); err != nil { // uid
			return a, err
		}
		if _, err = d.u32(); err != nil { // gid
			return a, err
		}
	}
	if flags&attrPerms != 0 {
		if a.Perms, err = d.u32(); err != nil {
			return a, err
		}
		a.HasPerms = true
	}
	if flags&attrAcmodtime != 0 {
		if _, err = d.u32(); err != nil { // atime
			return a, err
		}
		if _, err = d.u32(); err != nil { // mtime
			return a, err
		}
	}
	if flags&attrExtended != 0 {
		n, err := d.u32()
		if err != nil {
			return a, err
		}
		for i := uint32(0); i < n; i++ {
			if err = d.skipStr(); err != nil {
				return a, err
			}
			if err = d.skipStr(); err != nil {
				return a, err
			}
		}
	}
	return a, nil
}

// ---------------------------------------------------------------------------
// 客户端
// ---------------------------------------------------------------------------

// sftpClient 是一个串行化的 SFTP v3 会话:请求/应答成对互斥(SFTP 允许
// 流水线,串行是 v1 的正确性优先选择),请求 id 精确匹配应答。
type sftpClient struct {
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader
	// watchdog 非空时,每个完成的请求/应答交换都会喂它一记活动信号
	//(naslo-tu32 会话级 IO 预算的证据面:静默远端在 idle 预算内暴露,
	// 健康但慢的长会话不受总时长预算误伤)。测试直连构造的客户端为 nil。
	watchdog *sessionWatchdog

	mu         sync.Mutex
	nextID     uint32
	version    uint32
	extensions map[string]string
}

// dialSSH 完成到端点的 TCP 拨号与 SSH 握手(两个阶段各有自己的超时:
// net.DialTimeout 与 ClientConfig.Timeout),返回已建立的 SSH 客户端。
// 子系统协商与版本交换(openSubsystem)不在此内——那两步阻塞在无
// deadline 的通道 IO 上,由调用方的会话看门狗兜底(naslo-tu32)。
func dialSSH(ep Endpoint) (*ssh.Client, error) {
	if ep.Host == "" || ep.Port == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "sftp endpoint registration is incomplete",
			"field", "host/port")
	}
	pinned, err := pinnedFingerprint(ep.HostKeyFingerprint)
	if err != nil {
		return nil, err
	}
	var auth ssh.AuthMethod
	switch {
	case len(ep.PrivateKeyPEM) > 0:
		var signer ssh.Signer
		if ep.KeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(ep.PrivateKeyPEM, []byte(ep.KeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(ep.PrivateKeyPEM)
		}
		if err != nil {
			// 密钥材料或口令不可用:typed;细节不含任何密钥字节。
			return nil, errs.E(errs.CodeUnauthorized,
				"sftp: client key is not usable (check key material and passphrase)")
		}
		auth = ssh.PublicKeys(signer)
	case ep.Password != "":
		auth = ssh.Password(ep.Password)
	default:
		return nil, errs.E(errs.CodeSchemaInvalid, "sftp endpoint registration carries no credential",
			"field", "auth")
	}

	addr := net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port))
	// 宿主钥不匹配是确定性安全拒绝:x/crypto 的握手包装不保留 typed 错
	// 误链,闭包捕获后原样上抛(绝不降格成瞬态词)。
	var hostKeyErr error
	cfg := &ssh.ClientConfig{
		User: ep.User,
		Auth: []ssh.AuthMethod{auth},
		// 宿主钥算法钉定 ed25519 优先:注册指纹钉的就是 ed25519 宿主钥
		//(现代 NAS/OpenSSH/sftpgo 普遍生成;无 ed25519 的服务器在握手
		// 处 typed 失败——确定性边界,不是静默降级)。不钉定算法时,
		// 协商结果取决于服务器 HostKey 配置顺序,指纹钉扎会因此漂移。
		HostKeyAlgorithms: []string{"ssh-ed25519"},
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			if !fingerprintMatches(pinned, key) {
				// 不打印对端钥内容(密钥材料纪律);只报钉扎事实。
				hostKeyErr = errs.E(CodeSFTPHostKeyMismatch,
					"remote host key does not match the pinned fingerprint; refusing to continue")
				return hostKeyErr
			}
			return nil
		},
		Timeout: ep.dialTimeout(),
	}
	conn, err := net.DialTimeout("tcp", addr, ep.dialTimeout())
	if err != nil {
		return nil, errs.E(errs.CodeDependencyBlocked, "sftp: cannot reach "+addr+": "+err.Error())
	}
	sconn, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		if hostKeyErr != nil {
			return nil, hostKeyErr
		}
		return nil, classifyHandshakeFailure(err, ep)
	}
	return ssh.NewClient(sconn, chans, reqs), nil
}

// dialSFTP 建立到端点的 SSH 连接并打开 SFTP 子系统。宿主钥经注册表
// 钉扎的指纹强制校验——不匹配是确定性 typed 拒绝,没有「忽略宿主钥」
// 的形状。cleanup 关闭底层连接;调用方负责在用毕后调用。
//
// 会话级 IO 无看门狗(看门狗属 withSession 的装配面,naslo-tu32);本函数
// 保留给测试与一次性诊断直连。
func dialSFTP(ep Endpoint) (c *sftpClient, cleanup func(), err error) {
	client, err := dialSSH(ep)
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { client.Close() }
	c, err = openSubsystem(client)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return c, cleanup, nil
}

// openSubsystem 打开 sftp 子系统并完成版本协商。子系统缺席/协议版本
// 不符是确定性「端点类不支持」裁决(domainsync.ErrCapabilityUnsupported)——
// 端点可达但不支持本 transport 类。
func openSubsystem(client *ssh.Client) (*sftpClient, error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, wrapSessionErr(err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		sess.Close()
		return nil, wrapSessionErr(err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		sess.Close()
		return nil, wrapSessionErr(err)
	}
	if err := sess.RequestSubsystem("sftp"); err != nil {
		sess.Close()
		return nil, capabilityUnsupported("sftp subsystem is not available: " + err.Error())
	}
	c := &sftpClient{sess: sess, stdin: stdin, stdout: stdout, extensions: map[string]string{}}
	if err := c.init(); err != nil {
		sess.Close()
		return nil, err
	}
	return c, nil
}

func (c *sftpClient) init() error {
	var e sfpEnc
	e.byteVal(fxpInit)
	e.u32(sftpV3)
	if err := writeFrame(c.stdin, e.buf.Bytes()); err != nil {
		return wrapSessionErr(err)
	}
	typ, payload, err := readFrame(c.stdout)
	if err != nil {
		return capabilityUnsupported("peer did not speak the sftp protocol: " + err.Error())
	}
	if typ != fxpVersion {
		return capabilityUnsupported(fmt.Sprintf("sftp init answered packet type %d", typ))
	}
	d := &sfpDec{buf: payload}
	v, err := d.u32()
	if err != nil {
		return err
	}
	if v < sftpV3 {
		return capabilityUnsupported(fmt.Sprintf("server speaks sftp v%d, this client requires v>=%d", v, sftpV3))
	}
	c.version = v
	for d.off < len(d.buf) {
		name, err := d.str()
		if err != nil {
			break
		}
		data, err := d.str()
		if err != nil {
			break
		}
		c.extensions[name] = data
	}
	return nil
}

// call 发送一个带自增 id 的请求并匹配应答,返回 (type, payload)。
// 每次完成的请求/应答交换喂一记看门狗活动信号(naslo-tu32:idle 预算以
// 「远端多久没有完成任何应答」为证据,健康但慢的长会话持续续命,
// 静默远端在预算内暴露)。
func (c *sftpClient) call(typ byte, build func(e *sfpEnc, id uint32)) (byte, []byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextID
	c.nextID++
	var e sfpEnc
	e.byteVal(typ)
	e.u32(id)
	build(&e, id)
	if err := writeFrame(c.stdin, e.buf.Bytes()); err != nil {
		return 0, nil, wrapSessionErr(err)
	}
	for {
		rtyp, payload, err := readFrame(c.stdout)
		if err != nil {
			return 0, nil, wrapSessionErr(err)
		}
		if rtyp == fxpVersion {
			return 0, nil, errs.E(errs.CodeInternal, "sftp: unexpected VERSION outside init")
		}
		d := &sfpDec{buf: payload}
		rid, err := d.u32()
		if err != nil {
			return 0, nil, err
		}
		if rid != id {
			continue // 乱序应答(串行下不该发生,防御性跳过)
		}
		if c.watchdog != nil {
			c.watchdog.kicked()
		}
		return rtyp, payload, nil
	}
}

// status 期待一个 STATUS 应答并翻译。
func (c *sftpClient) status(typ byte, build func(e *sfpEnc, id uint32)) error {
	rtyp, payload, err := c.call(typ, build)
	if err != nil {
		return err
	}
	if rtyp != fxpStatus {
		return errs.E(errs.CodeInternal, fmt.Sprintf("sftp: expected STATUS, got packet type %d", rtyp))
	}
	return decodeStatus(payload)
}

func decodeStatus(payload []byte) error {
	d := &sfpDec{buf: payload}
	if _, err := d.u32(); err != nil { // id(已在 call 匹配)
		return err
	}
	code, err := d.u32()
	if err != nil {
		return err
	}
	msg, _ := d.str() // message(部分服务器省略)
	_, _ = d.str()    // language
	return statusErr(code, msg)
}

// --- 具体操作 ---------------------------------------------------------------

// realpath 解析规范绝对路径。
func (c *sftpClient) realpath(path string) (string, error) {
	rtyp, payload, err := c.call(fxpRealpath, func(e *sfpEnc, _ uint32) {
		e.str(path)
	})
	if err != nil {
		return "", err
	}
	if rtyp != fxpName {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("sftp: realpath answered type %d", rtyp))
	}
	names, err := decodeNames(payload)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		return "", errs.E(errs.CodeInternal, "sftp: realpath must answer exactly one name")
	}
	return names[0].Filename, nil
}

// stat 观察一个路径(v3 STAT 对 symlink 解引用;枚举侧类型判断用
// readdir 自带 attrs,本函数用于围栏与发布观察)。
func (c *sftpClient) stat(path string) (attrs, error) {
	rtyp, payload, err := c.call(fxpStat, func(e *sfpEnc, _ uint32) {
		e.str(path)
	})
	if err != nil {
		return attrs{}, err
	}
	switch rtyp {
	case fxpAttrs:
		d := &sfpDec{buf: payload}
		if _, err := d.u32(); err != nil {
			return attrs{}, err
		}
		return d.attrs()
	case fxpStatus:
		return attrs{}, decodeStatus(payload)
	default:
		return attrs{}, errs.E(errs.CodeInternal, fmt.Sprintf("sftp: stat answered type %d", rtyp))
	}
}

// lstat 观察一个路径而不解引用符号链接(v3 LSTAT,draft-ietf-secsh-
// filexfer-02 §5:native lstat 语义)。寻址面围栏的观察原语(naslo-twpdy):
// 与 readdir 自带 attrs 的 lstat 语义同源,枚举面与寻址面的链接语义因此
// 一致——Scan 跳过的 symlink 绝不成为 Read/Verify/Delete 的内容。
func (c *sftpClient) lstat(path string) (attrs, error) {
	rtyp, payload, err := c.call(fxpLstat, func(e *sfpEnc, _ uint32) {
		e.str(path)
	})
	if err != nil {
		return attrs{}, err
	}
	switch rtyp {
	case fxpAttrs:
		d := &sfpDec{buf: payload}
		if _, err := d.u32(); err != nil {
			return attrs{}, err
		}
		return d.attrs()
	case fxpStatus:
		return attrs{}, decodeStatus(payload)
	default:
		return attrs{}, errs.E(errs.CodeInternal, fmt.Sprintf("sftp: lstat answered type %d", rtyp))
	}
}

// readlink 观察一个路径的符号链接目标(v3 READLINK,核心操作)。成功
// (NAME 应答)即该路径是链接——独立于 LSTAT 的 symlink 证据,防「LSTAT
// 与 STAT 同实现」的服务器失真类;失败(任何 STATUS)= 不是链接(或服务器
// 不实现该原语),围栏按 LSTAT 事实结算。
func (c *sftpClient) readlink(path string) (string, error) {
	rtyp, payload, err := c.call(fxpReadlink, func(e *sfpEnc, _ uint32) {
		e.str(path)
	})
	if err != nil {
		return "", err
	}
	if rtyp == fxpStatus {
		return "", decodeStatus(payload)
	}
	if rtyp != fxpName {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("sftp: readlink answered type %d", rtyp))
	}
	names, err := decodeNames(payload)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		return "", errs.E(errs.CodeInternal, "sftp: readlink must answer exactly one name")
	}
	return names[0].Filename, nil
}

// exists 把「不可达/失败」与「确定不存在」分开:调用面据此区分 typed
// 缺失与基础设施故障。
func (c *sftpClient) exists(path string) (bool, attrs, error) {
	a, err := c.stat(path)
	switch {
	case err == nil:
		return true, a, nil
	case errors.Is(err, errSFTPNoSuchFile):
		return false, attrs{}, nil
	default:
		return false, attrs{}, err
	}
}

func (c *sftpClient) opendir(path string) (string, error) {
	rtyp, payload, err := c.call(fxpOpendir, func(e *sfpEnc, _ uint32) {
		e.str(path)
	})
	if err != nil {
		return "", err
	}
	if rtyp == fxpStatus {
		return "", decodeStatus(payload)
	}
	if rtyp != fxpHandle {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("sftp: opendir answered type %d", rtyp))
	}
	return decodeHandle(payload)
}

// readdir 返回一页条目;目录读完时返回 io.EOF。
func (c *sftpClient) readdir(handle string) ([]name, error) {
	rtyp, payload, err := c.call(fxpReaddir, func(e *sfpEnc, _ uint32) {
		e.str(handle)
	})
	if err != nil {
		return nil, err
	}
	switch rtyp {
	case fxpName:
		return decodeNames(payload)
	case fxpStatus:
		return nil, decodeStatus(payload)
	default:
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("sftp: readdir answered type %d", rtyp))
	}
}

func (c *sftpClient) closeHandle(handle string) error {
	return c.status(fxpClose, func(e *sfpEnc, _ uint32) {
		e.str(handle)
	})
}

func (c *sftpClient) open(path string, pflags uint32) (string, error) {
	rtyp, payload, err := c.call(fxpOpen, func(e *sfpEnc, _ uint32) {
		e.str(path)
		e.u32(pflags)
		e.u32(0) // attrs flags:空(尺寸由写入事实决定)
	})
	if err != nil {
		return "", err
	}
	if rtyp == fxpStatus {
		return "", decodeStatus(payload)
	}
	if rtyp != fxpHandle {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("sftp: open answered type %d", rtyp))
	}
	return decodeHandle(payload)
}

func (c *sftpClient) readAt(handle string, off uint64) ([]byte, error) {
	rtyp, payload, err := c.call(fxpRead, func(e *sfpEnc, _ uint32) {
		e.str(handle)
		e.u64(off)
		e.u32(readChunk)
	})
	if err != nil {
		return nil, err
	}
	switch rtyp {
	case fxpData:
		// DATA 载荷是 [id][s data]:按字符串解码(长度前缀不是内容——
		// 真实服务器竖切钉出的 bug,详见 vertical_test)。
		d := &sfpDec{buf: payload}
		if _, err := d.u32(); err != nil {
			return nil, err
		}
		s, err := d.str()
		if err != nil {
			return nil, err
		}
		return []byte(s), nil
	case fxpStatus:
		return nil, decodeStatus(payload)
	default:
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("sftp: read answered type %d", rtyp))
	}
}

func (c *sftpClient) writeAt(handle string, off uint64, data []byte) error {
	return c.status(fxpWrite, func(e *sfpEnc, _ uint32) {
		e.str(handle)
		e.u64(off)
		e.str(string(data))
	})
}

// fsync 冲刷文件句柄(持久纪律:close 不是 durable 的证据;扩展缺席是
// typed UNSUPPORTED——能力面已在探针按扩展协商关掉对应模式,这里是
// 未过门禁的写面的最后防线)。
func (c *sftpClient) fsync(handle string) error {
	if _, ok := c.extensions[extFsync]; !ok {
		return errs.E(errs.CodeUnsupported,
			"sftp: server does not advertise "+extFsync+"; durability cannot be proven for writes")
	}
	rtyp, payload, err := c.call(fxpExtended, func(e *sfpEnc, _ uint32) {
		e.str(extFsync)
		e.str(handle)
	})
	if err != nil {
		return err
	}
	switch rtyp {
	case fxpExtendedReply:
		return nil
	case fxpStatus:
		return decodeStatus(payload)
	default:
		return errs.E(errs.CodeInternal, fmt.Sprintf("sftp: fsync answered type %d", rtyp))
	}
}

// mkdir 创建目录;调用面用 exists 观察处理「已存在」(幂等判定交给
// 写后必观察,不猜服务端状态词)。
func (c *sftpClient) mkdir(path string) error {
	return c.status(fxpMkdir, func(e *sfpEnc, _ uint32) {
		e.str(path)
		e.u32(0)
	})
}

func (c *sftpClient) remove(path string) error {
	return c.status(fxpRemove, func(e *sfpEnc, _ uint32) {
		e.str(path)
	})
}

// posixRename 原子替换发布(扩展)。扩展未协商时 typed UNSUPPORTED:
// 先删后改的替代形状留下「无对象窗口」,违背围栏纪律,宁可拒绝。
func (c *sftpClient) posixRename(oldPath, newPath string) error {
	if _, ok := c.extensions[extPosixRename]; !ok {
		return errs.E(errs.CodeUnsupported,
			"sftp: server does not advertise "+extPosixRename+"; atomic conditional replace is unavailable")
	}
	rtyp, payload, err := c.call(fxpExtended, func(e *sfpEnc, _ uint32) {
		e.str(extPosixRename)
		e.str(oldPath)
		e.str(newPath)
	})
	if err != nil {
		return err
	}
	switch rtyp {
	case fxpExtendedReply:
		return nil
	case fxpStatus:
		return decodeStatus(payload)
	default:
		return errs.E(errs.CodeInternal, fmt.Sprintf("sftp: posix-rename answered type %d", rtyp))
	}
}

// rename 经典 SSH_FXP_RENAME(type 18;draft-ietf-secsh-filexfer-02 §7.6,
// 核心操作,无扩展门槛)。草案语义:目标已存在必须是错误——OpenSSH
// 对常规文件用 link(2) 实现「race-free rename」(EEXIST → SSH_FX_FAILURE,
// 确定性拒绝,真机竖切钉死);posix-rename@openssh.com 扩展正是为「有意
// 覆盖」而设,两者语义互补。注意该语义按 OpenSSH PROTOCOL 属实现自选:
// 把 RENAME 做成 rename(2) 覆盖的服务端类不受本原语背书(已登记边界,
// 见 transport.WriteNoReplace;钉扎类 = OpenSSH,竖切在案)。
func (c *sftpClient) rename(oldPath, newPath string) error {
	return c.status(fxpRename, func(e *sfpEnc, _ uint32) {
		e.str(oldPath)
		e.str(newPath)
	})
}

// --- 帧读写 -----------------------------------------------------------------

func writeFrame(w io.Writer, payload []byte) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > maxPacketLen {
		return 0, nil, fmt.Errorf("sftp: packet length %d out of bounds", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, nil, err
	}
	return buf[0], buf[1:], nil
}

func decodeHandle(payload []byte) (string, error) {
	d := &sfpDec{buf: payload}
	if _, err := d.u32(); err != nil {
		return "", err
	}
	return d.str()
}

func decodeNames(payload []byte) ([]name, error) {
	d := &sfpDec{buf: payload}
	if _, err := d.u32(); err != nil {
		return nil, err
	}
	count, err := d.u32()
	if err != nil {
		return nil, err
	}
	if count > 100000 {
		return nil, errs.E(errs.CodeInternal, "sftp: readdir page exceeds sane bound")
	}
	out := make([]name, 0, count)
	for i := uint32(0); i < count; i++ {
		fn, err := d.str()
		if err != nil {
			return nil, err
		}
		if err := d.skipStr(); err != nil { // longname
			return nil, err
		}
		a, err := d.attrs()
		if err != nil {
			return nil, err
		}
		out = append(out, name{Filename: fn, Attrs: a})
	}
	return out, nil
}

// --- 错误分类辅助 -------------------------------------------------------------

// capabilityUnsupported 构造携带细节的「确定性不支持」错误(errors.Is
// 命中域 sentinel)。
func capabilityUnsupported(detail string) error {
	return fmt.Errorf("%w: %s", domainsync.ErrCapabilityUnsupported, detail)
}

// wrapSessionErr 把 SSH 会话级故障保持为依赖类 typed(瞬态,无能力裁决)。
func wrapSessionErr(err error) error {
	return errs.E(errs.CodeDependencyBlocked, "sftp session failure: "+err.Error())
}

// classifyHandshakeFailure 区分「可达但不是 SSH/SFTP」与「瞬态握手失败」:
// 复拨一次只读 banner——对端说的第一句话不是 SSH-2.x 版本串,就是协议
// 类缺席(确定性裁决);说得出来(比如认证阶段失败)则不构成能力裁决。
// banner 探测带小额重试:对端监听器可能在迭代间隙瞬态拒连(真实 nc 循环
// 钉出的行为),那不是协议裁决。
func classifyHandshakeFailure(handshakeErr error, ep Endpoint) error {
	const attempts = 3
	for i := 0; i < attempts; i++ {
		conn, err := net.DialTimeout("tcp",
			net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port)), bannerPeekTimeout)
		if err != nil {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		_ = conn.SetReadDeadline(timeNow().Add(bannerPeekTimeout))
		buf := make([]byte, 64)
		n, rerr := conn.Read(buf)
		conn.Close()
		if rerr != nil && n == 0 {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		if !strings.HasPrefix(string(buf[:n]), "SSH-") {
			return capabilityUnsupported("peer does not speak SSH (banner mismatch)")
		}
		break // 对端确实是 SSH:握手失败另有原因,不构成能力裁决
	}
	return wrapSessionErr(handshakeErr)
}
