import { vi } from "vitest";

export interface TusRequestRecord {
  method: string;
  url: string;
  headers: Record<string, string>;
  body: unknown;
  aborted: boolean;
}

export interface TusResponseRecord {
  status: number;
  headers?: Record<string, string>;
  body?: string;
}

export type TusResponder = (request: TusRequestRecord) => TusResponseRecord | null | Promise<TusResponseRecord | null>;

/** Installs a small XHR surface for tus-js-client tests and records its
 * standard tus requests. Return null from the responder to leave a request
 * pending until the test aborts it. */
export function stubTusXHR(responder: TusResponder): TusRequestRecord[] {
  const calls: TusRequestRecord[] = [];

  class FakeXMLHttpRequest {
    readonly upload: { onprogress: ((event: ProgressEvent) => void) | null } = { onprogress: null };
    onload: ((event: ProgressEvent) => void) | null = null;
    onerror: ((event: ProgressEvent) => void) | null = null;
    onabort: ((event: ProgressEvent) => void) | null = null;
    responseText = "";
    status = 0;
    responseURL = "";
    timeout = 0;
    withCredentials = false;

    private method = "";
    private url = "";
    private requestHeaders: Record<string, string> = {};
    private responseHeaders: Record<string, string> = {};
    private record: TusRequestRecord | null = null;

    open(method: string, url: string): void {
      this.method = method;
      this.url = url;
    }

    setRequestHeader(name: string, value: string): void {
      this.requestHeaders[name] = value;
    }

    getResponseHeader(name: string): string | null {
      const key = Object.keys(this.responseHeaders).find((candidate) => candidate.toLowerCase() === name.toLowerCase());
      return key === undefined ? null : this.responseHeaders[key] ?? null;
    }

    getAllResponseHeaders(): string {
      return Object.entries(this.responseHeaders).map(([name, value]) => name + ": " + value + "\r\n").join("");
    }

    send(body: unknown = null): void {
      const record: TusRequestRecord = {
        method: this.method,
        url: this.url,
        headers: { ...this.requestHeaders },
        body,
        aborted: false,
      };
      this.record = record;
      calls.push(record);
      void Promise.resolve(responder(record)).then((response) => {
        if (response === null || record.aborted) return;
        this.status = response.status;
        this.responseText = response.body ?? "";
        this.responseHeaders = response.headers ?? {};
        this.onload?.(new ProgressEvent("load"));
      }).catch(() => {
        if (!record.aborted) this.onerror?.(new ProgressEvent("error"));
      });
    }

    abort(): void {
      if (this.record !== null) this.record.aborted = true;
      this.onabort?.(new ProgressEvent("abort"));
      this.onerror?.(new ProgressEvent("error"));
    }
  }

  vi.stubGlobal("XMLHttpRequest", FakeXMLHttpRequest);
  return calls;
}
