import { apiRequest } from "./api.ts";
import {
  parseHistory,
  parseOverview,
  windowLabel,
  type HistorySample,
} from "./view.ts";

const hour = 3600000;
const day = 24 * hour;
const maxSamples = 10000;
const chartBins = 80;
const maxChartWindows = 8;

export function historyCSV(samples: HistorySample[]): string {
  const rows = [
    ["provedor", "janela", "uso_percentual", "coleta_utc", "reset_utc"],
  ];
  for (const sample of samples) {
    for (const window of sample.windows) {
      rows.push([
        sample.provider,
        window.name,
        String(window.used),
        new Date(sample.collectedAt).toISOString(),
        new Date(window.resetsAt).toISOString(),
      ]);
    }
  }
  return (
    rows
      .map((row) =>
        row.map((value) => `"${value.replaceAll('"', '""')}"`).join(","),
      )
      .join("\r\n") + "\r\n"
  );
}

function select(doc: Document, label: string, options: string[][]) {
  const field = doc.createElement("label");
  const input = doc.createElement("select");
  field.append(label, input);
  for (const [value, text] of options) {
    const option = doc.createElement("option");
    option.value = value!;
    option.textContent = text!;
    input.append(option);
  }
  return { field, input };
}

function comparison(
  doc: Document,
  samples: HistorySample[],
  now: number,
): HTMLElement {
  const result = doc.createElement("section");
  type Point = { at: number; reset: number; used: number };
  const pointsByWindow = new Map<string, Point[]>();
  for (const sample of samples) {
    const at = Date.parse(sample.collectedAt);
    for (const window of sample.windows) {
      let points = pointsByWindow.get(window.name);
      if (points === undefined) {
        points = [];
        pointsByWindow.set(window.name, points);
      }
      points.push({ at, reset: Date.parse(window.resetsAt), used: window.used });
    }
  }
  let chartCount = 0;
  for (const [name, points] of pointsByWindow) {
    let duration = 0;
    const period = name.replace(/_(primary|secondary)$/, "");
    if (period.endsWith("seven_day")) duration = 7 * day;
    if (period.endsWith("five_hour")) duration = 5 * hour;
    const minutes = /^minutes_(\d+)$/.exec(period);
    if (minutes) duration = Number(minutes[1]) * 60000;
    if (!duration) continue;
    const current = points.find(
      (p) => p.at <= now && p.reset > now && p.reset - duration <= now,
    );
    if (!current) continue;
    if (chartCount === maxChartWindows) {
      const note = doc.createElement("p");
      note.textContent = "Mostrando até 8 janelas. O CSV inclui as demais.";
      result.append(note);
      break;
    }
    chartCount++;
    let previousReset = 0;
    for (const point of points) {
      if (
        point.reset <= current.reset - duration &&
        point.reset > previousReset
      ) {
        previousReset = point.reset;
      }
    }
    const heading = doc.createElement("h3");
    let label = windowLabel(period);
    if (name.endsWith("_primary")) {
      label += " (primária)";
    } else if (name.endsWith("_secondary")) {
      label += " (secundária)";
    }
    heading.textContent = label;
    const svg = doc.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "-4 -4 408 108");
    svg.setAttribute("role", "img");
    const bins = new Map<
      string,
      { fraction: number; used: number; at: number; previous: boolean }
    >();
    for (const point of points) {
      const previous = point.reset === previousReset;
      if (!previous && point.reset !== current.reset) continue;
      const fraction = (point.at - (point.reset - duration)) / duration;
      if (!Number.isFinite(fraction) || fraction < 0 || fraction > 1) continue;
      const key = `${previous}:${Math.min(chartBins - 1, Math.floor(chartBins * fraction))}`;
      const existing = bins.get(key);
      if (existing === undefined || point.at > existing.at) {
        bins.set(key, { fraction, used: point.used, at: point.at, previous });
      }
    }
    let currentCount = 0;
    let previousCount = 0;
    let maximum = 100;
    for (const point of bins.values()) {
      maximum = Math.max(maximum, point.used);
    }
    svg.setAttribute(
      "aria-label",
      `${label}: uso de 0 a ${maximum}% desde o início de cada ciclo`,
    );
    for (const point of bins.values()) {
      const dot = doc.createElementNS(svg.namespaceURI!, "circle");
      dot.setAttribute("cx", String(400 * point.fraction));
      dot.setAttribute("cy", String(100 * (1 - point.used / maximum)));
      dot.setAttribute("r", point.previous ? "2.5" : "1.5");
      dot.setAttribute("fill", point.previous ? "#b66e28" : "#227aa8");
      svg.append(dot);
      if (point.previous) previousCount++;
      else currentCount++;
    }
    const caption = doc.createElement("p");
    caption.textContent = `Escala: 0 a ${maximum}%. Azul: atual (${currentCount} pontos). Laranja: último ciclo anterior observado (${previousCount}). Cada ponto mostra a última leitura de um trecho da janela. Trechos sem leitura ficam vazios.`;
    result.append(heading, svg, caption);
  }
  if (!result.childNodes.length)
    result.textContent =
      "Sem leituras de um ciclo atual com duração conhecida.";
  return result;
}

export function historyTools(
  doc: Document,
  origin: string,
  token: string,
  personal: boolean,
) {
  const panel = doc.createElement("details");
  panel.className = "history-tools";
  const summary = doc.createElement("summary");
  summary.textContent = "Comparar ciclos ou exportar CSV";
  const account = select(doc, "Conta", []);
  const provider = select(doc, "Provedor", [
    ["claude", "Claude"],
    ["codex", "Codex"],
    ["antigravity", "Antigravity"],
  ]);
  const dates = [new Date(Date.now() - 14 * day), new Date()].map(
    (date, index) => {
      const label = doc.createElement("label");
      const input = doc.createElement("input");
      input.type = "date";
      input.value = date.toISOString().slice(0, 10);
      label.append(index === 0 ? "De (UTC)" : "Até (UTC, inclusive)", input);
      return { label, input };
    },
  );
  const compare = doc.createElement("button");
  compare.textContent = "Comparar ciclo atual e anterior";
  const download = doc.createElement("button");
  download.textContent = "Exportar período em CSV";
  const output = doc.createElement("div");
  output.setAttribute("role", "status");
  panel.append(summary);
  let accountStatus: "pending" | "loading" | "ready" = personal
    ? "ready"
    : "pending";
  if (!personal) {
    account.input.disabled = compare.disabled = download.disabled = true;
    panel.append(account.field);
    panel.addEventListener("toggle", async () => {
      if (!panel.open || accountStatus !== "pending") return;
      accountStatus = "loading";
      output.textContent = "Carregando contas…";
      const response = await apiRequest(origin, "/v1/overview", token, "GET");
      if (!response.ok) {
        accountStatus = "pending";
        output.textContent = `${response.message} Feche e reabra para tentar de novo.`;
        return;
      }
      const parsed = parseOverview(response.body);
      if (!parsed.ok) {
        accountStatus = "pending";
        output.textContent = `${parsed.message} Feche e reabra para tentar de novo.`;
        return;
      }
      const groups = parsed.value.accounts ?? [];
      for (const row of groups) {
        const option = doc.createElement("option");
        option.value = row.id;
        option.textContent = row.label;
        account.input.append(option);
      }
      accountStatus = "ready";
      const empty = groups.length === 0;
      account.input.disabled = compare.disabled = download.disabled = empty;
      output.textContent = empty
        ? "Nenhuma conta ou dispositivo disponível para consulta."
        : "";
    });
  }
  panel.append(
    provider.field,
    ...dates.map((d) => d.label),
    compare,
    download,
    output,
  );
  async function run(csv: boolean) {
    if (
      accountStatus !== "ready" ||
      (!personal && account.input.selectedIndex < 0)
    )
      return;
    const now = Date.now();
    const start = dates[0]!.input.valueAsNumber;
    const end = dates[1]!.input.valueAsNumber + day;
    const from = csv ? start : Math.max(start, now - 14 * day);
    const until = csv ? end : Math.min(end, now + 1);
    if (!Number.isFinite(from) || !Number.isFinite(until) || from >= until) {
      output.textContent = "Informe um período válido.";
      return;
    }
    compare.disabled = download.disabled = true;
    account.input.disabled = provider.input.disabled = true;
    for (const date of dates) {
      date.input.disabled = true;
    }
    output.textContent = "Buscando leituras…";
    try {
      const params = new URLSearchParams({
        limit: "100",
        provider: provider.input.value,
        from: new Date(from).toISOString(),
        until: new Date(until).toISOString(),
      });
      if (!personal) params.set("account", account.input.value);
      const base = personal ? "/v1/account/samples" : "/v1/samples";
      const samples: HistorySample[] = [];
      while (panel.isConnected) {
        const response = await apiRequest(
          origin,
          `${base}?${params}`,
          token,
          "GET",
        );
        if (!response.ok) {
          output.textContent = response.message;
          return;
        }
        const page = parseHistory(response.body);
        if (!page.ok) {
          output.textContent = page.message;
          return;
        }
        samples.push(...page.value.samples);
        if (
          samples.length > maxSamples ||
          (samples.length === maxSamples && page.value.hasMore)
        ) {
          output.textContent =
            "O período tem mais de 10.000 amostras. Escolha um intervalo menor e tente de novo.";
          return;
        }
        if (!page.value.hasMore) break;
        if (
          !page.value.nextCursor ||
          params.get("cursor") === page.value.nextCursor
        )
          throw new Error("cursor");
        params.set("cursor", page.value.nextCursor);
      }
      if (!panel.isConnected) return;
      if (!csv) {
        output.replaceChildren(comparison(doc, samples, now));
        return;
      }
      const url = URL.createObjectURL(
        new Blob([historyCSV(samples)], { type: "text/csv;charset=utf-8" }),
      );
      const link = doc.createElement("a");
      link.href = url;
      link.download = "historico.csv";
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      output.textContent = `CSV gerado com ${samples.length} amostras.`;
    } catch {
      output.textContent = "Não foi possível concluir a leitura do histórico.";
    } finally {
      compare.disabled = download.disabled = false;
      account.input.disabled = provider.input.disabled = false;
      for (const date of dates) {
        date.input.disabled = false;
      }
    }
  }
  compare.onclick = () => void run(false);
  download.onclick = () => void run(true);
  return panel;
}
