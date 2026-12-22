#!/usr/bin/env node
/**
 * UI 审查专用明文反代(仅测试环境使用,不进产品代码):
 * 模拟器里的 Flutter 客户端只会讲明文 http,而 nasd-e2e harness 只监听
 * 内存自签 HTTPS——产品 HTTP 客户端没有 badCertificateCallback(也不该
 * 为测试加后门)。这里在宿主起一个明文 HTTP 服务器,逐请求转发到
 * https://127.0.0.1:<port>(拒绝证书校验),原样透传状态码/头部/流式体
 * (含 SSE 长连接)。
 *
 *   node scripts/mobile-api-proxy.mjs <listenPort> <upstreamPort>
 */
import http from "node:http";
import https from "node:https";

const listenPort = Number(process.argv[2] ?? "8090");
const upstreamPort = Number(process.argv[3] ?? "7458");

const agent = new https.Agent({ rejectUnauthorized: false });

const server = http.createServer((req, res) => {
  const chunks = [];
  req.on("data", (chunk) => chunks.push(chunk));
  req.on("end", () => {
    const body = chunks.length > 0 ? Buffer.concat(chunks) : undefined;
    if (process.env["PROXY_LOG"] === "1") {
      console.log(`${req.method} ${req.url}${body !== undefined ? ` body=${body.toString("utf8").slice(0, 300)}` : ""}`);
    }
    const upstream = https.request(
      {
        host: "127.0.0.1",
        port: upstreamPort,
        method: req.method,
        path: req.url,
        headers: { ...req.headers, host: `127.0.0.1:${String(upstreamPort)}` },
        agent,
      },
    (upstreamRes) => {
      if (process.env["PROXY_LOG"] === "1") {
        console.log(`  -> ${String(upstreamRes.statusCode)} ${req.method} ${req.url}`);
      }
      if (process.env["PROXY_LOG_BYTES"] === "1" && req.url.includes("/thumbnail")) {
        const chunks = [];
        upstreamRes.on("data", (chunk) => chunks.push(chunk));
        upstreamRes.on("end", () => {
          const body = Buffer.concat(chunks);
          console.log(`  thumbnail bytes: ${String(body.length)} head=${body.subarray(0, 24).toString("hex")}`);
          res.writeHead(upstreamRes.statusCode ?? 502, upstreamRes.headers);
          res.end(body);
        });
        return;
      }
      res.writeHead(upstreamRes.statusCode ?? 502, upstreamRes.headers);
      upstreamRes.pipe(res);
    },
    );
    upstream.on("error", (error) => {
      if (!res.headersSent) res.writeHead(502, { "content-type": "application/json" });
      res.end(JSON.stringify({ error: { code: "PROXY_ERROR", message: String(error) } }));
    });
    if (body !== undefined) upstream.write(body);
    upstream.end();
  });
});

server.listen(listenPort, "0.0.0.0", () => {
  console.log(`mobile-api-proxy: http://0.0.0.0:${String(listenPort)} -> https://127.0.0.1:${String(upstreamPort)}`);
});
