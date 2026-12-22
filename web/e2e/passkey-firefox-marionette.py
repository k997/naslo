#!/usr/bin/env python3
# passkey-firefox-marionette.py — 第二家真实浏览器(Firefox 155)的 passkey
# 验收 driver(naslo-bnw 有界补验)。只读驱动,不改任何实现代码。
#
# 状态(naslo-m8go 收口,2026-10-09):本脚本已退役为取证工件——7/8 步
# 卡点钉死为 GeckoDriver/Marionette 上游已知不可靠,不再在此路径投入:
#   geckodriver CHANGES.md「Known problems」(0.34.0/0.35.0/0.36.0 三版
#   连续在册)逐字:"Virtual Authenticator endpoints are currently
#   unreliable. Since their introduction in geckodriver 0.34.0, several
#   Virtual Authenticator endpoints have been reported as not working or
#   behaving unexpectedly, and users are recommended to avoid the use of
#   these commands until the known issues have been resolved."——与实测
#   同形:AddVirtualAuthenticator 返回 OK,内容进程 create() 永不落定
#   (下文 7/8 记录为当时的原始证据)。功能落点是 Marionette 侧 W3C
#   WebAuthn automation(Bug 1846574,Firefox 118)。
# Firefox 腿的正解已落地:playwright 1.61+ 的 browserContext.credentials
# (驱动层虚拟 authenticator,不经浏览器内置 WebAuthn 栈,官方 release
# notes:「works in all browsers」)——web/e2e/passkey-firefox.spec.ts +
# playwright.config.ts 的 passkey-firefox 项目,三腿绿。
#
# 历史状态(naslo-bnw 有界补验结论,2026-10-07):部分通过 5/8——
#   Marionette 握手/会话(webauthn:virtualAuthenticators=true)/内置虚拟
#   authenticator 铸造/导航/首装(或口令登录复用)全部确定性通过;注册腿
#   钉死在 navigator.credentials.create():虚拟 authenticator 已在册
#   (AddVirtualAuthenticator 返回 id),setup options 200 逐字到手,但
#   create() 永不落定(20s race 先行,形状同 Chromium 全绿腿)。
#   headless 手势门假设已被证伪:Xvfb headed 真窗口(moz:headless:false)
#   复现同一挂死——卡点是内容进程的 create() 事务未被在册虚拟
#   authenticator 服务(Gecko 侧路由,预算内未决)。证据与逐字输出见
#   naslo-bnw 验收报告。
# 原理与出处:Firefox 155 的 Marionette 远程代理实现了 W3C WebAuthn
# automation 规范——omni.ja 内 chrome/remote/content/marionette/
# webauthn.sys.mjs(虚拟 authenticator 全套)与 driver.sys.mjs 的
# "WebAuthn:*" 命令表,由会话能力 webauthn:virtualAuthenticators 门控。
# 本 driver 用原生 Marionette TCP 协议(协议 3,长度分帧 JSON)直驱真
# Firefox headless;历史 softtoken pref(security.webauth.webauthn_enable_
# softtoken 等)在 155 已不存在(omni.ja 全量 grep 零命中,7871 个条目)。
#
# 前置:harness 实例已在 localhost:7432 起好(-addr localhost:7432,RPID=
# localhost 由 -addr 导出),bootstrap token 未消费(全新数据目录)。
# 用法:python3 web/e2e/passkey-firefox-marionette.py
import json
import os
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.request

HARNESS = "https://localhost:7432"
INFO_FILE = ".e2e-data-passkey/harness.json"
FIREFOX_BIN = os.environ.get(
    "FIREFOX_BIN", os.path.expanduser("~/.cache/ms-playwright/firefox-1543/firefox/firefox")
)
MARIONETTE_PORT = 2828
E2E_PASSWORD = "e2e-smoke-password"  # 满足服务端密码策略(auth: ≥12 runes)

steps = []


def step(name, ok, detail=""):
    steps.append((name, ok, detail))
    print(("PASS " if ok else "FAIL ") + name + (" — " + detail if detail else ""), flush=True)
    if not ok:
        finish(1)


def finish(code):
    print(f"\n=== {len([s for s in steps if s[1]])}/{len(steps)} steps passed ===", flush=True)
    sys.exit(code)


# --- Marionette 协议 3(长度分帧 JSON)-------------------------------------


class Marionette:
    def __init__(self, port=MARIONETTE_PORT, timeout=90):
        self.sock = socket.create_connection(("127.0.0.1", port), timeout=timeout)
        self.seq = 0

    def _read_frame(self):
        buf = b""
        while b":" not in buf:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("marionette closed during frame header")
            buf += chunk
        digits, _, rest = buf.partition(b":")
        need = int(digits)
        while len(rest) < need:
            chunk = self.sock.recv(4096)
            if not chunk:
                raise ConnectionError("marionette closed during frame payload")
            rest += chunk
        return json.loads(rest[:need])

    def _send_frame(self, payload):
        data = json.dumps(payload).encode()
        self.sock.sendall(f"{len(data)}:".encode() + data)

    def handshake(self):
        msg = self._read_frame()
        assert msg.get("marionetteProtocol") == 3, f"unexpected protocol: {msg}"
        return msg

    def cmd(self, name, params=None):
        self.seq += 1
        self._send_frame([0, self.seq, name, params or {}])
        resp = self._read_frame()
        assert resp[0] == 1 and resp[1] == self.seq, f"out of sync: {resp}"
        err, result = resp[2], resp[3]
        if err is not None:
            raise RuntimeError(f"{name} error: {json.dumps(err)[:400]}")
        return result

    def quit(self):
        try:
            self.cmd("Marionette:Quit", {})
        except Exception:
            pass
        self.sock.close()


def exec_script(m, script, args=None):
    """同步脚本:语句体,最后一行表达式的值即返回值。"""
    return m.cmd("WebDriver:ExecuteScript", {"script": script, "args": args or []})["value"]


def exec_async(m, body, args=None, timeout_ms=45000):
    """异步脚本:evaluate.sys.mjs 把脚本包成 (function(){ <body>
    }).apply(null, arguments) 并把完成回调压进 arguments 末尾。"""
    m.cmd("WebDriver:SetTimeouts", {"script": timeout_ms})
    # evaluate.sys.mjs:脚本包成 (function(){ <body> }).apply(null, args),
    # args 进函数自带的 arguments;异步时完成回调压在 arguments 末项
    # (文件头文档:「accessed through arguments[arguments.length - 1]」)。
    script = """
const done = arguments[arguments.length - 1];
(async () => {
""" + body + """
})().then(v => done(v), e => done({error: String(e)}));
"""
    return m.cmd("WebDriver:ExecuteAsyncScript", {"script": script, "args": args or []})["value"]


def wait_for(m, body, want=True, timeout_s=20, poll=0.3):
    deadline = time.time() + timeout_s
    last = None
    while time.time() < deadline:
        last = exec_script(m, body)
        if last == want:
            return True
        time.sleep(poll)
    print("  (last poll value: " + json.dumps(last)[:200] + ")", flush=True)
    return False


# --- 页面内执行的 JS 体(与 web/e2e/passkey.spec.ts 的形状同源)-------------

BOOTSTRAP_JS = f"""
const r = await fetch('/api/v1/setup/bootstrap', {{
  method: 'POST', headers: {{'Content-Type': 'application/json'}},
  body: JSON.stringify({{token: arguments[0], password: '{E2E_PASSWORD}'}})}});
return {{status: r.status, body: (await r.text()).slice(0, 300)}};
"""

LOGIN_JS = f"""
const r = await fetch('/api/v1/login', {{
  method: 'POST', headers: {{'Content-Type': 'application/json'}},
  body: JSON.stringify({{loginName: 'admin', password: '{E2E_PASSWORD}'}})}});
return {{status: r.status, body: (await r.text()).slice(0, 200)}};
"""

WIZARD_JS = """
const csrf = document.cookie.split(';').map(s => s.trim())
  .find(s => s.startsWith('naslo_csrf=')).slice('naslo_csrf='.length);
const h = {'Content-Type': 'application/json', 'X-CSRF-Token': decodeURIComponent(csrf)};
const post = async (p, d) => {
  const r = await fetch(p, {method: 'POST', headers: h, body: JSON.stringify(d)});
  if (!r.ok) throw new Error(p + ' -> ' + r.status + ' ' + await r.text());
};
await post('/api/v1/setup/nas', {name: 'e2e-nas'});
await post('/api/v1/setup/timezone', {timezone: 'UTC'});
await post('/api/v1/setup/network', {skip: true});
const sr = await fetch('/api/v1/setup/storage');
if (!sr.ok) throw new Error('storage -> ' + sr.status + ' ' + await sr.text());
const devices = (await sr.json()).devices;
if (!devices.length) throw new Error('no canned devices');
await post('/api/v1/setup/storage', {device: devices[0].id});
await post('/api/v1/setup/complete', {});
return 'completed';
"""

REGISTER_JS = """
const b64u2b = v => {
  const n = v.replace(/-/g,'+').replace(/_/g,'/');
  const bin = atob(n + '='.repeat((4 - n.length % 4) % 4));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
};
const b2b64u = b => btoa(String.fromCharCode(...b))
  .replace(/\\+/g,'-').replace(/\\//g,'_').replace(/=+$/,'');
const csrf = document.cookie.split(';').map(s => s.trim())
  .find(s => s.startsWith('naslo_csrf=')).slice('naslo_csrf='.length);
const h = {'Content-Type': 'application/json', 'X-CSRF-Token': decodeURIComponent(csrf)};
const ck = [];
const sr0 = await fetch('/api/v1/account/passkey/setup', {method: 'POST', headers: h});
ck.push('setup:' + sr0.status);
if (!sr0.ok) return {checkpoints: ck, fail: 'setup ' + sr0.status + ' ' + await sr0.text()};
const options = (await sr0.json()).publicKey;
ck.push('decoded');
options.challenge = b64u2b(options.challenge);
options.user.id = b64u2b(options.user.id);
ck.push('challenge-decoded, calling create');
let cred;
try {
  cred = await Promise.race([
    navigator.credentials.create({publicKey: options}),
    new Promise((_, rej) => setTimeout(() => rej(new Error('CREATE_HUNG_20S')), 20000)),
  ]);
  ck.push('create:resolved');
} catch (e) {
  return {checkpoints: ck, createError: String(e) + ' | name=' + (e && e.name)};
}
const resp = cred.response;
const credentialJSON = {
  id: cred.id, rawId: b2b64u(new Uint8Array(cred.rawId)), type: cred.type,
  response: {
    clientDataJSON: b2b64u(new Uint8Array(resp.clientDataJSON)),
    attestationObject: b2b64u(new Uint8Array(resp.attestationObject)),
    transports: resp.getTransports ? resp.getTransports() : undefined,
  },
  clientExtensionResults: {},
};
ck.push('serialized');
const er = await fetch('/api/v1/account/passkey/enable', {
  method: 'POST', headers: h,
  body: JSON.stringify({label: 'firefox marionette key', credential: credentialJSON})});
ck.push('enable:' + er.status);
return {checkpoints: ck, status: er.status, body: (await er.text()).slice(0, 300)};
"""


def fetch_js(url, method="GET", body=None):
    body_line = f"body: {json.dumps(body)}," if body is not None else ""
    return f"""
const h = {{'Content-Type': 'application/json'}};
const csrf = document.cookie.split(';').map(s => s.trim())
  .find(s => s.startsWith('naslo_csrf='));
if (csrf !== undefined) h['X-CSRF-Token'] = decodeURIComponent(csrf.slice('naslo_csrf='.length));
const r = await fetch({json.dumps(url)}, {{method: {json.dumps(method)}, headers: h,
  {body_line} credentials: 'include'}});
return {{status: r.status, body: (await r.text()).slice(0, 300)}};
"""


def element_id(ref):
    if isinstance(ref, dict):
        for key in ("ELEMENT", "element-6066-11e4-a52e-4f735466cecf"):
            if key in ref:
                return ref[key]
        if "value" in ref:
            return element_id(ref["value"])
    return ref


def main():
    info = json.load(open(INFO_FILE))
    # 复用运行中的 harness 时 token 诚实为空(已认领)——只在全新路径要求
    # 64 hex;428+口令登录的复用路径不需要它。
    assert info["bootstrapToken"] == "" or len(info["bootstrapToken"]) == 64, \
        "bootstrap token shape"

    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    with urllib.request.urlopen(HARNESS + "/healthz", context=ctx, timeout=10) as r:
        assert b"ok" in r.read()
    step("harness healthz", True)

    profile = tempfile.mkdtemp(prefix="fx-marionette-")
    argv = [FIREFOX_BIN, "-no-remote", "-marionette", "-profile", profile, "about:blank"]
    # HEADLESS=0 → headed(Xvfb 虚拟显示下驱动真窗口;WebAuthn 门手势在
    # headless 挂死的对照实验,见文件头状态段)。
    if os.environ.get("HEADLESS", "1") != "0":
        argv.insert(1, "-headless")
    proc = subprocess.Popen(
        argv,
        stdout=open(os.path.join(profile, "fx.log"), "w"),
        stderr=subprocess.STDOUT,
    )
    m = None
    try:
        deadline = time.time() + 30
        while time.time() < deadline:
            if proc.poll() is not None:
                raise RuntimeError("firefox exited early; log: " +
                                   open(os.path.join(profile, "fx.log")).read()[-800:])
            try:
                m = Marionette()
                break
            except OSError:
                time.sleep(0.4)
        if m is None:
            raise RuntimeError("marionette port never came up")
        hs = m.handshake()
        step("marionette handshake", True,
             f"app={hs.get('applicationType')} proto={hs.get('marionetteProtocol')}")

        # cmd.parameters 整体就是 capabilities(Capabilities.fromJSON 平铺
        # Object.entries,无 firstMatch/alwaysMatch 协商)。
        caps = m.cmd("WebDriver:NewSession", {
            "acceptInsecureCerts": True,
            "webauthn:virtualAuthenticators": True,
        })
        step("WebDriver:NewSession(webauthn:virtualAuthenticators=true)", True,
             f"sessionId={str(caps.get('sessionId', ''))[:12]}… caps={json.dumps(caps.get('capabilities', {}))[:400]}")

        auth = m.cmd("WebAuthn:AddVirtualAuthenticator", {
            "protocol": "ctap2", "transport": "internal",
            "hasResidentKey": True, "hasUserVerification": True,
            "isUserConsenting": True, "isUserVerified": True,
        })
        step("WebAuthn:AddVirtualAuthenticator", True, f"→ {json.dumps(auth)[:120]}")

        m.cmd("WebDriver:Navigate", {"url": HARNESS + "/login"})
        step("navigate /login", True)

        if info["bootstrapToken"] == "":
            # 复用运行中的 harness:token 诚实为空,跳过 bootstrap。
            boot = {"status": 428}
        else:
            boot = exec_async(m, BOOTSTRAP_JS, args=[info["bootstrapToken"]])
        if boot.get("status") == 200:
            step("bootstrap via in-page fetch (fresh harness)", True, json.dumps(boot)[:160])
            wizard = exec_async(m, WIZARD_JS)
            step("setup wizard to completed", wizard == "completed", f"→ {wizard}")
        elif boot.get("status") == 428:
            # 复用运行中的 harness(bootstrap 已消费):口令登录建立会话
            # (口令是加法模型下的完整凭据;成功清限流账,无失败路径)。
            step("bootstrap 428 = reused harness (honest already-completed)", True,
                 json.dumps(boot)[:160])
            login = exec_async(m, LOGIN_JS)
            step("password login for session (reuse path)", login.get("status") == 200,
                 json.dumps(login)[:160])
        else:
            step("bootstrap", False, json.dumps(boot)[:300])
            finish(1)

        reg = exec_async(m, REGISTER_JS)
        ok_reg = reg.get("status") == 200
        step("register passkey (real navigator.credentials.create)", ok_reg,
             json.dumps(reg)[:400])

        after = exec_async(m, fetch_js("/api/v1/account/passkeys"))
        step("enable revoked the session (observed 401)", after.get("status") == 401,
             json.dumps(after)[:200])

        # 断言腿走真 UI:回到 /login,点击页面上自己的 passkey 按钮。
        m.cmd("WebDriver:Navigate", {"url": HARNESS + "/login"})
        visible = wait_for(m,
            "(() => { const e = document.querySelector('[data-testid=login-passkey-button]');"
            " return !!e && !e.closest('[data-testid=login-passkey-section]').hidden; })()")
        step("passkey button visible (PublicKeyCredential present)", visible)

        ref = element_id(m.cmd("WebDriver:FindElement",
                               {"using": "css selector", "value": "[data-testid=login-passkey-button]"}))
        m.cmd("WebDriver:ElementClick", {"id": ref})
        step("click login-passkey-button (real UI)", True)

        landed = wait_for(m,
            "!!document.querySelector('[data-testid=desktop]')", timeout_s=25)
        step("passkey assertion signed in → desktop", landed)

        # 设备丢失恢复面:管理面移除(不需要丢失设备在场/证明)。
        listed = exec_async(m, fetch_js("/api/v1/account/passkeys"))
        ok_list = listed.get("status") == 200
        step("list passkeys after passkey login", ok_list, json.dumps(listed)[:220])
        if not ok_list:
            finish(1)
        cred_id = json.loads(listed["body"])["passkeys"][0]["id"]
        removed = exec_async(m, fetch_js("/api/v1/account/passkey/remove", "POST", {"id": cred_id}))
        step("remove the passkey (device-loss recovery face)",
             removed.get("status") == 200 and json.loads(removed["body"])["removed"] is True,
             json.dumps(removed)[:200])

        # 窃取场景:同一 authenticator(凭据仍在其中)再走登录 UI → 服务端
        # 单一公开答案 401,页面逐字呈现。
        m.cmd("WebDriver:Navigate", {"url": HARNESS + "/login"})
        visible2 = wait_for(m,
            "(() => { const e = document.querySelector('[data-testid=login-passkey-button]');"
            " return !!e && !e.closest('[data-testid=login-passkey-section]').hidden; })()")
        step("passkey button visible again", visible2)
        ref2 = element_id(m.cmd("WebDriver:FindElement",
                                {"using": "css selector", "value": "[data-testid=login-passkey-button]"}))
        m.cmd("WebDriver:ElementClick", {"id": ref2})
        refusal_shown = wait_for(m,
            "(() => { const e = document.querySelector('[data-testid=login-passkey-error]');"
            " return !!e && !e.hidden && e.textContent.includes('login: invalid credentials')"
            " && e.textContent.includes('UNAUTHORIZED'); })()", timeout_s=25)
        step("stolen credential refused with the single public answer (verbatim 401 envelope)",
             refusal_shown)

        print("\nCONCLUSION: real Firefox 155 (its own built-in virtual authenticator, "
              "W3C WebAuthn automation over Marionette) verified the full passkey arc "
              "against the real backend.", flush=True)
        finish(0)
    except Exception as exc:
        step("driver aborted", False, repr(exc))
        finish(1)
    finally:
        if m is not None:
            m.quit()
        try:
            proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.kill()


if __name__ == "__main__":
    main()
