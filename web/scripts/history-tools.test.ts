import assert from "node:assert/strict";
import { it } from "node:test";
import { JSDOM } from "jsdom";
import { historyCSV, historyTools } from "../src/history-tools.ts";

it("sobrepõe os dois ciclos da conta, inclusive pontos na próxima página", async () => {
  const dom = new JSDOM("<body></body>");
  const doc = dom.window.document;
  const reset = Date.now() + 3600000;
  const previousFetch = globalThis.fetch;
  const requests: URL[] = [];
  globalThis.fetch = async (input) => {
    const url = new URL(String(input));
    requests.push(url);
    const previous = url.searchParams.has("cursor");
    // The next quota window started an hour after the previous one ended.
    const end = previous ? reset - 6 * 3600000 : reset;
    return Response.json({
      data: [
        {
          sample_id: previous ? "prev" : "now",
          provider: "claude",
          collected_at: new Date(end - 2 * 3600000).toISOString(),
          windows: [
            {
              name: "five_hour",
              used: previous ? 30 : 120,
              resets_at: new Date(end).toISOString(),
            },
          ],
        },
      ],
      has_more: !previous,
      next_cursor: previous ? "" : "cursor2",
    });
  };
  try {
    const panel = historyTools(doc, "http://localhost", "", true);
    doc.body.append(panel);
    const ready = new Promise<void>((resolve) => {
      const observer = new dom.window.MutationObserver(() => {
        if (panel.querySelector("svg")) {
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(panel, { subtree: true, childList: true });
    });
    panel.querySelector("button")!.click();
    await ready;
    assert.deepEqual(
      requests.map((u) => u.pathname),
      ["/v1/account/samples", "/v1/account/samples"],
    );
    const dots = panel.querySelectorAll("circle");
    assert.equal(panel.querySelector("h3")?.textContent, "5 horas");
    assert.match(
      panel.querySelector("svg")?.getAttribute("aria-label") ?? "",
      /^5 horas: uso de 0 a 120%/,
    );
    assert.equal(dots.length, 2);
    assert.equal(dots[0]?.getAttribute("cx"), dots[1]?.getAttribute("cx"));
    assert.notEqual(dots[0]?.getAttribute("cy"), dots[1]?.getAttribute("cy"));
  } finally {
    globalThis.fetch = previousFetch;
    dom.window.close();
  }
});

it("exporta percentuais sem arredondar e converte datas para UTC", () => {
  const csv = historyCSV([
    {
      provider: "codex",
      sampleId: "one",
      collectedAt: "2026-11-29T22:00:00-03:00",
      windows: [
        {
          name: "five_hour",
          used: 42.5,
          resetsAt: "2026-11-30T02:00:00-03:00",
        },
      ],
    },
  ]);
  assert.match(
    csv,
    /"codex","five_hour","42.5","2026-11-30T01:00:00.000Z","2026-11-30T05:00:00.000Z"/,
  );
});

it("aguarda a conta correta antes de habilitar a consulta do operador", async () => {
  const dom = new JSDOM("<body></body>");
  const doc = dom.window.document;
  const previousFetch = globalThis.fetch;
  const requests: URL[] = [];
  let finishOverview!: (result: Response) => void;
  const overview = new Promise<Response>((resolve) => {
    finishOverview = resolve;
  });
  globalThis.fetch = async (input) => {
    const url = new URL(String(input));
    requests.push(url);
    if (url.pathname === "/v1/overview") return overview;
    return Response.json({ data: [], has_more: false });
  };
  try {
    const panel = historyTools(doc, "http://localhost", "synthetic", false);
    doc.body.append(panel);
    panel.open = true;
    panel.dispatchEvent(new dom.window.Event("toggle"));
    const compare = panel.querySelector("button")!;
    assert.equal(compare.disabled, true);
    compare.click();
    assert.deepEqual(
      requests.map((url) => url.pathname),
      ["/v1/overview"],
    );
    const ready = new Promise<void>((resolve) => {
      const observer = new dom.window.MutationObserver(() => {
        if (!compare.disabled) {
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(compare, { attributes: true });
    });
    finishOverview(
      Response.json({
        accounts: [{ id: "account-a", label: "Conta A", providers: [] }],
      }),
    );
    await ready;
    compare.click();
    assert.equal(requests[1]?.searchParams.get("account"), "account-a");
  } finally {
    globalThis.fetch = previousFetch;
    dom.window.close();
  }
});

it("interrompe uma consulta grande em vez de gerar um arquivo parcial", async () => {
  const dom = new JSDOM("<body></body>");
  const doc = dom.window.document;
  const previousFetch = globalThis.fetch;
  const pageData = Array.from({ length: 100 }, (_, index) => ({
    sample_id: `sample-${index}`,
    provider: "codex",
    collected_at: "2026-11-30T01:00:00.000Z",
    windows: [
      { name: "five_hour", used: 42, resets_at: "2026-11-30T02:00:00Z" },
    ],
  }));
  let pages = 0;
  globalThis.fetch = async () => {
    pages++;
    return Response.json({
      data: pageData,
      has_more: true,
      next_cursor: String(pages),
    });
  };
  try {
    const panel = historyTools(doc, "http://localhost", "", true);
    doc.body.append(panel);
    const download = [...panel.querySelectorAll("button")].at(-1)!;
    const finished = new Promise<void>((resolve) => {
      const observer = new dom.window.MutationObserver(() => {
        if (!download.disabled) {
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(download, { attributes: true });
    });
    download.click();
    await finished;
    assert.equal(pages, 100);
    assert.match(panel.textContent ?? "", /mais de 10\.000 amostras/);
  } finally {
    globalThis.fetch = previousFetch;
    dom.window.close();
  }
});

it("remove o rótulo de atraso assim que o alerta é desativado", async () => {
  const dom = new JSDOM('<div id="app"></div>', {
    url: "http://localhost/dispositivos",
  });
  const previousFetch = globalThis.fetch;
  let saved: unknown;
  globalThis.fetch = async (input, init) => {
    const url = new URL(String(input));
    if (url.pathname === "/v1/session")
      return Response.json({ provider: "github" });
    if (url.pathname === "/v1/account/devices") {
      return Response.json({
        data: [
          {
            id: "test",
            name: "Notebook",
            created_at: "2026-11-30T00:00:00Z",
            watch_minutes: 5,
            watch_state: "late",
          },
        ],
      });
    }
    if (url.pathname === "/v1/account/devices/test/watch") {
      saved = JSON.parse(String(init?.body));
      return Response.json({ minutes: 0 });
    }
    return new Response(null, { status: 404 });
  };
  try {
    const { start } = await import("../src/app.ts");
    const root = dom.window.document.querySelector<HTMLElement>("#app")!;
    const rendered = new Promise<void>((resolve) => {
      const observer = new dom.window.MutationObserver(() => {
        if (root.querySelector('input[name="minutes"]')) {
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(root, { childList: true, subtree: true });
    });
    start(root);
    await rendered;
    const input = root.querySelector<HTMLInputElement>(
      'input[name="minutes"]',
    )!;
    const status = [...root.querySelectorAll("p")].find(
      (p) => p.textContent === "Coleta atrasada",
    )!;
    assert.equal(status.hidden, false);
    const hidden = new Promise<void>((resolve) => {
      const observer = new dom.window.MutationObserver(() => {
        if (status.hidden) {
          observer.disconnect();
          resolve();
        }
      });
      observer.observe(status, { attributes: true });
    });
    input.value = "0";
    input.form!.requestSubmit();
    await hidden;
    assert.deepEqual(saved, { minutes: 0 });
  } finally {
    globalThis.fetch = previousFetch;
    dom.window.close();
  }
});
