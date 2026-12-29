import { describe, expect, it, vi } from "vitest";

// A tiny sessionStorage for the node test environment.
const store = new Map<string, string>();
vi.stubGlobal("sessionStorage", {
  getItem: (k: string) => store.get(k) ?? null,
  setItem: (k: string, v: string) => void store.set(k, v),
  removeItem: (k: string) => void store.delete(k),
});

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

async function fresh() {
  vi.resetModules();
  store.clear();
  const fetchMock = vi.fn<typeof fetch>();
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockResolvedValueOnce(json(200, { apiBaseUrl: "http://api.test/" }));
  const c = await import("./client");
  await c.loadConfig();
  fetchMock.mockReset();
  return { c, fetchMock };
}

describe("client", () => {
  it("refreshes only once when two calls race", async () => {
    const { c, fetchMock } = await fresh();
    c.setTokens("", "r1");
    let release!: () => void;
    fetchMock.mockImplementation(
      () => new Promise((ok) => (release = () => ok(json(200, { accessToken: "a2", refreshToken: "r2" })))),
    );
    const a = c.refresh();
    const b = c.refresh();
    release();
    expect(await a).toBe(true);
    expect(await b).toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(store.get("tb.admin.refresh")).toBe("r2");
  });

  it("signs out when the refresh token is refused", async () => {
    const { c, fetchMock } = await fresh();
    c.setTokens("a1", "r1");
    const out = vi.fn();
    c.onSignOut(out);
    fetchMock.mockResolvedValue(json(401, { title: "Unauthorized" }));
    expect(await c.refresh()).toBe(false);
    expect(out).toHaveBeenCalled();
    expect(c.hasSession()).toBe(false);
  });

  it("retries a request once after a 401, with the new token and the same body", async () => {
    const { c, fetchMock } = await fresh();
    c.setTokens("old", "r1");
    const seen: { url: string; auth: string | null; body: string }[] = [];
    fetchMock.mockImplementation(async (input) => {
      const req = input as Request;
      const body = await req.clone().text();
      seen.push({ url: req.url, auth: req.headers.get("Authorization"), body });
      if (req.url.endsWith("/v1/auth/refresh")) return json(200, { accessToken: "new", refreshToken: "r2" });
      return req.headers.get("Authorization") === "Bearer new" ? json(200, { items: [] }) : json(401, {});
    });
    // fetch(url, init) for refresh; normalise to a Request for the mock.
    const real = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation((i, init) => real(i instanceof Request ? i : new Request(i as string, init)));

    const r = await c.api().POST("/v1/admin/reconciliation", { body: { date: "2026-12-01" } });
    expect(r.response.status).toBe(200);
    const calls = seen.filter((s) => s.url.endsWith("/v1/admin/reconciliation"));
    expect(calls.map((s) => s.auth)).toEqual(["Bearer old", "Bearer new"]);
    expect(calls[1].body).toBe(calls[0].body);
  });

  it("formats problems and money", async () => {
    const { c } = await fresh();
    expect(c.problemCode({ type: "https://travelbuddy.app/problems/city-not-ready" })).toBe("city-not-ready");
    expect(c.problemText({ errors: [{ field: "reason", message: "too short" }] })).toBe("reason: too short");
    expect(c.problemText({ title: "Conflict", detail: "Already decided." })).toBe("Already decided.");
    expect(c.rupees(123450)).toBe("₹1,234.5");
    expect(c.rupees(null)).toBe("—");
  });
});
