import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  authedFetch,
  AUTH_TOKEN_KEY,
  AUTH_TOKEN_REQUEST_EVENT,
  type AuthTokenRequestDetail,
} from "./auth";

function respond(status: number) {
  return { status, ok: status < 400 } as Response;
}

/** Answer the next token prompt(s) with the given values, in order. */
function answerPrompts(...tokens: (string | null)[]) {
  const queue = [...tokens];
  const handler = (event: Event) => {
    const detail = (event as CustomEvent<AuthTokenRequestDetail>).detail;
    detail.resolve(queue.shift() ?? null);
  };
  window.addEventListener(AUTH_TOKEN_REQUEST_EVENT, handler);
  return () => window.removeEventListener(AUTH_TOKEN_REQUEST_EVENT, handler);
}

describe("authedFetch", () => {
  beforeEach(() => {
    localStorage.removeItem(AUTH_TOKEN_KEY);
    vi.restoreAllMocks();
  });

  it("attaches stored token and does not prompt on success", async () => {
    localStorage.setItem(AUTH_TOKEN_KEY, "stored-token");
    const fetchMock = vi.fn().mockResolvedValue(respond(200));
    vi.stubGlobal("fetch", fetchMock);

    const res = await authedFetch("/api/v1/mihomo/status");

    expect(res.status).toBe(200);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0][1].headers.Authorization).toBe(
      "Bearer stored-token"
    );
  });

  it("prompts on 401, stores entered token, retries", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(respond(401))
      .mockResolvedValueOnce(respond(200));
    vi.stubGlobal("fetch", fetchMock);
    const cleanup = answerPrompts("fresh-token");

    const res = await authedFetch("/api/v1/mihomo/status");
    cleanup();

    expect(res.status).toBe(200);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[1][1].headers.Authorization).toBe(
      "Bearer fresh-token"
    );
    expect(localStorage.getItem(AUTH_TOKEN_KEY)).toBe("fresh-token");
  });

  it("prompts again when entered token is wrong", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(respond(401))
      .mockResolvedValueOnce(respond(401))
      .mockResolvedValueOnce(respond(200));
    vi.stubGlobal("fetch", fetchMock);
    const cleanup = answerPrompts("wrong-token", "right-token");

    const res = await authedFetch("/api/v1/mihomo/status");
    cleanup();

    expect(res.status).toBe(200);
    expect(fetchMock).toHaveBeenCalledTimes(3);
    expect(localStorage.getItem(AUTH_TOKEN_KEY)).toBe("right-token");
  });

  it("returns 401 without retry when prompt is dismissed", async () => {
    const fetchMock = vi.fn().mockResolvedValue(respond(401));
    vi.stubGlobal("fetch", fetchMock);
    const cleanup = answerPrompts(null);

    const res = await authedFetch("/api/v1/mihomo/status");
    cleanup();

    expect(res.status).toBe(401);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
