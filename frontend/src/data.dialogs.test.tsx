import { expect, test, vi } from "vitest";
import { renderToString } from "react-dom/server";

vi.mock("@wailsio/runtime", () => ({ Call: {}, Clipboard: {}, Events: { On: () => () => {} } }));
Object.assign(globalThis, { window: globalThis, document: { querySelector: () => null, documentElement: { lang: "" }, addEventListener() {}, removeEventListener() {} } });
const { AddressInput, joinProxy, splitProxy } = await import("./proxies");
const { ExportDialog, ImportFrom } = await import("./transfer");

test("the address of a proxy is taken apart and put together", () => {
  for (const [text, kind, host, port, back] of [
    ["socks5://proxy.example:1080", "socks5", "proxy.example", "1080"], ["HTTP://10.0.0.1:3128/", "http", "10.0.0.1", "3128", "http://10.0.0.1:3128"],
    ["https://proxy", "https", "proxy", ""], ["http://[2001:db8::1]:8080", "http", "2001:db8::1", "8080"], ["http://[::1]", "http", "::1", ""],
    ["proxy.example:3128", "http", "proxy.example", "3128", "http://proxy.example:3128"], ["socks5://", "socks5", "", ""], ["", "http", "", "", "http://"],
    ["http://2001:db8::1", "http", "2001:db8::1", "", "http://[2001:db8::1]"], ["http://me:pw@proxy", "http", "me:pw@proxy", ""],
  ]) {
    expect(splitProxy(text)).toEqual({ kind, host, port });
    expect(joinProxy({ kind, host, port })).toBe(back ?? text);
  }
  // Another kind is not turned into one that is known.
  expect(splitProxy("ftp://x").host).toBe("ftp://x");
});

test("a proxy has three fields", () => {
  const html = renderToString(<AddressInput value="socks5://p:1081" set={() => {}} />);
  expect(html).toMatch(/<option value="socks5" selected/);
  expect(html).toContain('value="p"');
  expect(html).toContain('value="1081"');
});

test("export tells what does not come along, and import how a table looks", () => {
  const html = renderToString(<ExportDialog name="Site" onClose={() => {}} save={async () => ""} />);
  expect(html.match(/type="radio"/g)).toHaveLength(2);
  expect(html).toContain("Site");
  expect(renderToString(<ImportFrom onClose={() => {}} read={() => {}} />)).toContain("name,host,protocol,port");
});
