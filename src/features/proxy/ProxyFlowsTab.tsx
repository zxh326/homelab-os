import { tr } from "../../i18n/index.ts";
import { useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import {
  IconChevronRight as ChevronRight,
  IconCircleX as XCircle,
  IconSearch as Search,
} from "../../components/v5/KubaiIcons";
import type { NetworkSnapshot } from "../../types/network";
import { inferDeviceKind } from "../../engine/liveAdapter";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { fmtBytes } from "../../lib/format";
import { HardwareGlyph, type GlyphKind } from "../../components/HardwareGlyph";
import {
  CapsuleSeg,
  CenteredModal,
  MobileGlassHeader,
  ModalHeader,
  OutlineSeg,
  fmtCompactRate,
} from "../../components/v5/UniFiPrimitives";
import {
  cleanPolicyGroupName,
  flowTarget,
  formatMiddleEllipsis,
  resolveFlowClientDisplay,
  type ProxySubTab,
} from "./ProxyHelpers";
import { fetchSurgeRequests, type SurgeRequestItem, type SurgeRequestsResponse } from "./surgeApi";

function splitTargetHostPort(text: string): { host: string; port: string } {
  const m = text.match(/^(\[[^\]]+\]|[^:]+)(:\d+)$/);
  if (m) return { host: m[1], port: m[2] };
  return { host: text, port: "" };
}

function formatCompactHost(host: string, maxLen: number): string {
  if (host.length <= maxLen) return host;
  if (host.startsWith("[") || (host.includes(":") && !host.includes("."))) {
    return formatMiddleEllipsis(host, maxLen);
  }
  const labels = host.split(".");
  if (labels.length >= 3) {
    const lastTwo = labels.slice(-2).join(".");
    const isMultiTld = labels.length >= 4 && /^(?:co|com|org|net|gov|edu)\.[a-z]{2}$/i.test(lastTwo);
    const rootDomain = isMultiTld ? labels.slice(-3).join(".") : lastTwo;
    const prefixBudget = maxLen - rootDomain.length - 1;
    if (prefixBudget >= 4) {
      const rawPrefix = host.slice(0, prefixBudget).replace(/\.+$/, "");
      const prefix = rawPrefix.length >= 3 ? rawPrefix : host.slice(0, prefixBudget);
      return `${prefix}…${rootDomain}`;
    }
  }
  return formatMiddleEllipsis(host, maxLen);
}

export function TargetLabel({ text, compact = false }: { text: string; compact?: boolean }) {
  const { host, port } = splitTargetHostPort(text);
  const displayHost = formatCompactHost(host, compact ? 19 : 32);
  return (
    <span className="flex min-w-0 items-baseline text-left" title={text}>
      <span className="min-w-0 truncate">{displayHost}</span>
      {port && <span className="shrink-0">{port}</span>}
    </span>
  );
}

function actionBadgeClass(action: SurgeRequestItem["action"]): string {
  if (action === "proxy") {
    return "u5-badge whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]";
  }
  if (action === "reject") {
    return "u5-badge whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
  }
  return "u5-badge whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
}

function statusBadge(status: SurgeRequestItem["status"]) {
  switch (status) {
    case "failed":
      return <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">{tr("失败")}</span>;
    case "rejected":
      return <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">{tr("已拦截")}</span>;
    case "completed":
      return <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("已完成")}</span>;
    default:
      return <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">{tr("活跃中")}</span>;
  }
}

function fmtDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`;
  const m = Math.floor(ms / 60_000);
  const s = Math.round((ms % 60_000) / 1000);
  return `${m}m ${s}s`;
}

function translateTimingName(name: string): string {
  switch (name) {
    case "Rule Evaluating":
      return tr("规则评估");
    case "DNS Lookup":
      return tr("DNS 解析");
    case "Establishing TCP Connection":
      return tr("TCP 握手");
    case "TLS Handshake":
      return tr("TLS 握手");
    case "Proxy Handshake":
      return tr("代理握手");
    case "Connecting to Proxy":
      return tr("连接代理服务器");
    case "Waiting for Response":
      return tr("等待首包响应");
    default:
      return name;
  }
}

function SurgeRequestDetailModal({
  item,
  closedFallback,
  onClose,
  onTerminate,
}: {
  item: SurgeRequestItem | null;
  closedFallback: boolean;
  onClose: () => void;
  onTerminate: (id: string) => Promise<void>;
}) {
  const client = item ? resolveFlowClientDisplay(item.clientName, item.clientIp) : null;
  const totalTimingMs = useMemo(
    () => (item ? item.timingRecords.reduce((sum, t) => sum + Math.max(0, t.ms), 0) : 0),
    [item],
  );

  return (
    <CenteredModal open={Boolean(item)} onClose={onClose} maxWidth={680}>
      {item && (
        <>
          <ModalHeader
            title={
              <span className="flex flex-wrap items-center gap-2 whitespace-normal [overflow-wrap:anywhere]">
                <span>{flowTarget(item.host, item.port)}</span>
                {closedFallback ? (
                  <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("已结束")}</span>
                ) : (
                  statusBadge(item.status)
                )}
              </span>
            }
            subtitle={[
              client ? `${client.title}${client.subtitle ? ` (${client.subtitle})` : ""}` : item.clientIp,
              item.processName ? `${tr("进程")} ${item.processName}` : "",
              item.method,
              item.takeoverMode ? `Surge ${item.takeoverMode}` : "",
              item.remoteAddress ? `→ ${item.remoteAddress}` : "",
            ]
              .filter(Boolean)
              .join(" · ")}
            onClose={onClose}
          />

          <div className="flex max-h-[75vh] flex-col gap-3.5 overflow-y-auto px-5 pb-5 text-[length:var(--u5-fs-sm)] [overflow-wrap:anywhere]">
            {/* 4-card KPI grid */}
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("策略决策链路")}</div>
                <div className="mt-1 flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-sm)] font-medium">
                  {item.policyChain.length > 0 ? (
                    item.policyChain.map((hop, idx) => (
                      <span key={`${hop}-${idx}`} className="inline-flex items-center gap-1">
                        {idx > 0 && <span className="text-[var(--u5-ink-3)]">→</span>}
                        <span
                          className={
                            idx === item.policyChain.length - 1
                              ? actionBadgeClass(item.action)
                              : "rounded bg-[var(--u5-surface)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
                          }
                        >
                          {cleanPolicyGroupName(hop)}
                        </span>
                      </span>
                    ))
                  ) : (
                    <span className={actionBadgeClass(item.action)}>{cleanPolicyGroupName(item.policy)}</span>
                  )}
                </div>
              </div>

              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("命中规则")}</div>
                <div className="u5-mono mt-1 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                  {item.rule || "FINAL"}
                </div>
              </div>

              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("累计流量（↓ 下载 / ↑ 上传）")}</div>
                <div className="u5-mono mt-1 flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
                  <span className="font-semibold text-[var(--u5-ink)]">{fmtBytes(item.totalBytes)}</span>
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">↓ {fmtBytes(item.downBytes)}</span>
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">↑ {fmtBytes(item.upBytes)}</span>
                </div>
              </div>

              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("实时速率与峰值")}</div>
                <div className="u5-mono mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 font-medium">
                  {!closedFallback && item.status === "active" && (item.downRateMbps >= 0.001 || item.upRateMbps >= 0.001) ? (
                    <>
                      <span className="text-[var(--u5-ok)]">↓ {fmtCompactRate(item.downRateMbps)}</span>
                      <span className="text-[var(--u5-blue)]">↑ {fmtCompactRate(item.upRateMbps)}</span>
                    </>
                  ) : (
                    <span className="text-[var(--u5-ink-3)]">
                      {item.status === "active" && !closedFallback ? tr("当前空闲") : fmtDuration(item.durationMs)}
                    </span>
                  )}
                </div>
                {(item.maxDownRateMbps >= 0.001 || item.maxUpRateMbps >= 0.001) && (
                  <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {tr("峰值")} ↓ {fmtCompactRate(item.maxDownRateMbps)} / ↑ {fmtCompactRate(item.maxUpRateMbps)}
                  </div>
                )}
              </div>
            </div>

            {item.processPath && (
              <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("本机进程路径")}</div>
                <div className="u5-mono mt-0.5 break-all text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {item.processPath}
                </div>
              </div>
            )}

            {/* Surge timing breakdown waterfall */}
            {item.timingRecords.length > 0 && (
              <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3">
                <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                  <span className="font-semibold text-[var(--u5-ink)]">{tr("建连耗时拆解")}</span>
                  <span className="u5-mono text-[var(--u5-ink-3)]">
                    {tr("合计 {0} ms", totalTimingMs.toFixed(1))}
                  </span>
                </div>
                <div className="flex flex-col gap-1.5">
                  {item.timingRecords.map((trItem, idx) => {
                    const pct = totalTimingMs > 0 ? Math.max(3, (trItem.ms / totalTimingMs) * 100) : 10;
                    const barColor =
                      idx === 0
                        ? "bg-[var(--u5-blue)]"
                        : idx === 1
                          ? "bg-[var(--u5-ok)]"
                          : idx === 2
                            ? "bg-[var(--u5-warn)]"
                            : "bg-indigo-500";
                    return (
                      <div key={`${trItem.name}-${idx}`} className="flex items-center gap-2 text-[length:var(--u5-fs-xs)]">
                        <span className="w-28 shrink-0 truncate text-[var(--u5-ink-2)]" title={trItem.name}>
                          {translateTimingName(trItem.name)}
                        </span>
                        <div className="h-2 flex-1 overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                          <div className={`h-full rounded-full ${barColor}`} style={{ width: `${Math.min(100, pct)}%` }} />
                        </div>
                        <span className="u5-mono w-16 shrink-0 text-right font-medium text-[var(--u5-ink)]">
                          {trItem.ms.toFixed(1)} ms
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {/* Surge native connection notes */}
            {item.notes.length > 0 && (
              <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 p-3">
                <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                  <span className="font-semibold text-[var(--u5-ink)]">{tr("Surge 连接追踪日志 (Notes)")}</span>
                  <span className="u5-mono text-[var(--u5-ink-3)]">{tr("{0} 条", item.notes.length)}</span>
                </div>
                <div className="u5-mono flex max-h-52 flex-col gap-1 overflow-y-auto text-[11px] leading-relaxed text-[var(--u5-ink-2)]">
                  {item.notes.map((line, i) => {
                    const isErr = /error|fail|timeout|reject|reset/i.test(line);
                    const isRule = /\[Rule\]/i.test(line);
                    return (
                      <div
                        key={i}
                        className={`rounded px-1.5 py-0.5 ${
                          isErr
                            ? "bg-[var(--u5-bad-soft)]/70 text-[var(--u5-bad)]"
                            : isRule
                              ? "bg-[var(--u5-blue-soft)]/50 text-[var(--u5-blue)]"
                              : ""
                        }`}
                      >
                        {line}
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {item.status === "active" && !closedFallback && (
              <div className="flex justify-end pt-1">
                <button
                  type="button"
                  onClick={() => {
                    void onTerminate(item.id);
                    onClose();
                  }}
                  className="u5-btn u5-btn-danger"
                >
                  <XCircle size={14} />
                  {tr("立即断开连接")}
                </button>
              </div>
            )}
          </div>
        </>
      )}
    </CenteredModal>
  );
}

interface ProxyFlowsTabProps {
  snap: NetworkSnapshot;
  compact: boolean;
  flowQuery: string;
  onFlowQueryChange: (q: string) => void;
  onSubTabChange: (tab: ProxySubTab) => void;
  onTerminateFlow: (id: string) => Promise<void>;
}

type FlowScope = "active" | "recent";
type FlowFilter = "all" | "proxy" | "direct" | "failed" | "reject";
type FlowSortKey = "rate" | "downRate" | "upRate" | "total" | "time" | "client" | "destination" | "egress";
type FlowSortDir = "asc" | "desc";

const FLOW_SORT_OPTIONS: Array<{ id: FlowSortKey; label: string }> = [
  { id: "rate", label: tr("按总速率") },
  { id: "downRate", label: tr("按下载速率") },
  { id: "upRate", label: tr("按上传速率") },
  { id: "total", label: tr("按累计流量") },
  { id: "time", label: tr("按发起时间") },
  { id: "client", label: tr("按终端") },
  { id: "destination", label: tr("按目标地址") },
  { id: "egress", label: tr("按策略出口") },
];

export function ProxyFlowsTab({
  snap,
  compact,
  flowQuery,
  onFlowQueryChange,
  onSubTabChange,
  onTerminateFlow,
}: ProxyFlowsTabProps) {
  const [scope, setScope] = useState<FlowScope>("active");
  const [filter, setFilter] = useState<FlowFilter>("all");
  const [sortBy, setSortBy] = useState<FlowSortKey>("rate");
  const [sortDir, setSortDir] = useState<FlowSortDir>("desc");
  const [resp, setResp] = useState<SurgeRequestsResponse | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [fallbackItem, setFallbackItem] = useState<SurgeRequestItem | null>(null);

  const liveRefresh = useContext(LiveRefresh);
  const abortRef = useRef<AbortController | null>(null);

  const loadRequests = useCallback(async () => {
    if (document.hidden) return;
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    const data = await fetchSurgeRequests(scope, ctrl.signal);
    if (!ctrl.signal.aborted && data) {
      setResp(data);
    }
  }, [scope]);

  useEffect(() => {
    const stop = pollVisible(loadRequests, () => abortRef.current?.abort(), 2000, liveRefresh);
    return () => stop();
  }, [loadRequests, liveRefresh]);

  const handleScopeChange = (next: FlowScope) => {
    setScope(next);
    setFilter("all");
    if (next === "recent" && (sortBy === "rate" || sortBy === "downRate" || sortBy === "upRate")) {
      setSortBy("time");
      setSortDir("desc");
    } else if (next === "active" && sortBy === "time") {
      setSortBy("rate");
      setSortDir("desc");
    }
  };

  const toggleSort = (col: FlowSortKey) => {
    if (sortBy === col) {
      setSortDir((d) => (d === "desc" ? "asc" : "desc"));
    } else {
      setSortBy(col);
      setSortDir(col === "client" || col === "destination" || col === "egress" ? "asc" : "desc");
    }
  };

  const items = resp?.items ?? [];

  const liveSelected = useMemo(
    () => (selectedId ? items.find((it) => it.id === selectedId) ?? null : null),
    [selectedId, items],
  );

  useEffect(() => {
    if (liveSelected) setFallbackItem(liveSelected);
  }, [liveSelected]);

  const selectedItem = selectedId ? (liveSelected ?? (fallbackItem?.id === selectedId ? fallbackItem : null)) : null;
  const selectedClosed = Boolean(selectedId && !liveSelected && scope === "active");

  const counts = useMemo(() => {
    let proxy = 0;
    let direct = 0;
    let failed = 0;
    let reject = 0;
    for (const it of items) {
      if (it.action === "proxy") proxy++;
      else if (it.action === "direct") direct++;
      else if (it.action === "reject") reject++;
      if (it.status === "failed") failed++;
    }
    return { all: items.length, proxy, direct, failed, reject };
  }, [items]);

  const filteredItems = useMemo(() => {
    const q = flowQuery.trim().toLowerCase();
    const list = items.filter((it) => {
      if (filter === "proxy" && it.action !== "proxy") return false;
      if (filter === "direct" && it.action !== "direct") return false;
      if (filter === "reject" && it.action !== "reject") return false;
      if (filter === "failed" && it.status !== "failed") return false;
      if (q) {
        const hay = `${it.clientName} ${it.clientIp} ${it.processName} ${it.host} ${it.rule} ${it.policyChain.join(" ")} ${it.method}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const dir = sortDir === "asc" ? 1 : -1;
    return [...list].sort((a, b) => {
      let diff = 0;
      switch (sortBy) {
        case "rate":
          diff = a.rateMbps - b.rateMbps;
          break;
        case "downRate":
          diff = a.downRateMbps - b.downRateMbps;
          break;
        case "upRate":
          diff = a.upRateMbps - b.upRateMbps;
          break;
        case "total":
          diff = a.totalBytes - b.totalBytes;
          break;
        case "time":
          diff = a.startTs - b.startTs;
          break;
        case "client":
          diff = `${a.clientName} ${a.processName}`.localeCompare(`${b.clientName} ${b.processName}`, "zh-CN");
          break;
        case "destination":
          diff = a.host.localeCompare(b.host, "en");
          break;
        case "egress":
          diff = a.policy.localeCompare(b.policy, "zh-CN");
          break;
      }
      if (diff !== 0) return diff * dir;
      if (b.rateMbps !== a.rateMbps) return b.rateMbps - a.rateMbps;
      return b.totalBytes - a.totalBytes;
    });
  }, [items, filter, flowQuery, sortBy, sortDir]);

  const clientKindByIp = useMemo(() => {
    const m = new Map<string, GlyphKind>();
    for (const c of snap.clients) {
      if (c.ip) m.set(c.ip, c.kind);
    }
    return m;
  }, [snap.clients]);

  const resolveGlyph = (it: SurgeRequestItem): GlyphKind =>
    clientKindByIp.get(it.clientIp) ?? inferDeviceKind(it.clientName, "", "", it.clientIp);

  const handleTerminate = async (id: string) => {
    await onTerminateFlow(id);
    await loadRequests();
  };

  const filterOptions: Array<{ id: FlowFilter; label: string }> =
    scope === "recent"
      ? [
          { id: "all", label: tr("全部 ({0})", counts.all) },
          { id: "proxy", label: tr("代理 ({0})", counts.proxy) },
          { id: "direct", label: tr("直连 ({0})", counts.direct) },
          { id: "failed", label: tr("失败 ({0})", counts.failed) },
          { id: "reject", label: tr("拦截 ({0})", counts.reject) },
        ]
      : [
          { id: "all", label: tr("全部 ({0})", counts.all) },
          { id: "proxy", label: tr("代理 ({0})", counts.proxy) },
          { id: "direct", label: tr("直连 ({0})", counts.direct) },
          { id: "reject", label: tr("拦截 ({0})", counts.reject) },
        ];

  return (
    <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3.5 px-4 py-3 lg:gap-5 lg:px-8 lg:py-6">
      {compact && (
        <div className="flex flex-col gap-3">
          <MobileGlassHeader
            title={tr("实时连接")}
            right={
              <button
                type="button"
                onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
                aria-label={tr("全局搜索")}
                className="u5-glass-btn"
              >
                <Search size={17} strokeWidth={1.9} />
              </button>
            }
          />
          <OutlineSeg
            ariaLabel={tr("代理页面切换")}
            value="flows"
            onChange={onSubTabChange}
            options={[
              { id: "overview", label: tr("流向") },
              { id: "policy", label: tr("策略与节点") },
              { id: "flows", label: tr("实时连接") },
            ]}
          />
        </div>
      )}

      {/* Top Surge scope + filter + sort + search toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <CapsuleSeg<FlowScope>
            value={scope}
            onChange={handleScopeChange}
            options={[
              { id: "active", label: tr("活跃连接 ({0})", resp?.activeCount ?? snap.flows.length) },
              { id: "recent", label: tr("最近请求 ({0})", resp?.recentCount ?? 0) },
            ]}
          />
          {!compact && (
            <CapsuleSeg<FlowFilter>
              value={filter}
              onChange={setFilter}
              options={filterOptions}
            />
          )}
        </div>

        <div className="flex w-full items-center gap-2 sm:w-auto">
          <div className="flex shrink-0 items-center gap-1">
            <select
              aria-label={tr("排序方式")}
              value={sortBy}
              onChange={(e) => {
                const next = e.target.value as FlowSortKey;
                setSortBy(next);
                setSortDir(next === "client" || next === "destination" || next === "egress" ? "asc" : "desc");
              }}
              className="h-8 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)] outline-none transition hover:border-[var(--u5-blue)]/50 focus:border-[var(--u5-blue)]"
            >
              {FLOW_SORT_OPTIONS.map((opt) => (
                <option key={opt.id} value={opt.id}>
                  {opt.label}
                </option>
              ))}
            </select>
            <button
              type="button"
              onClick={() => setSortDir((d) => (d === "desc" ? "asc" : "desc"))}
              title={sortDir === "desc" ? tr("当前降序，点击切换升序") : tr("当前升序，点击切换降序")}
              aria-label={sortDir === "desc" ? tr("切换为升序") : tr("切换为降序")}
              className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)] transition hover:border-[var(--u5-blue)]/50 hover:text-[var(--u5-ink)]"
            >
              {sortDir === "desc" ? "↓" : "↑"}
            </button>
          </div>

          <div className={`u5-search flex-1 sm:w-[240px] sm:flex-none ${compact ? "u5-search-raised" : ""}`}>
            <Search size={compact ? 15 : 14} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              type="search"
              value={flowQuery}
              onChange={(e) => onFlowQueryChange(e.target.value)}
              placeholder={tr("搜索域名 / 进程 / 终端 / 策略")}
              aria-label={tr("搜索连接或请求")}
            />
          </div>
        </div>
      </div>

      {compact && (
        <div className="flex items-center gap-1 overflow-x-auto border-b border-[var(--u5-hairline)] pb-1">
          {filterOptions.map((opt) => {
            const active = filter === opt.id;
            return (
              <button
                key={opt.id}
                type="button"
                onClick={() => setFilter(opt.id)}
                className={`shrink-0 rounded-full px-3 py-1 text-[length:var(--u5-fs-xs)] font-medium transition ${
                  active
                    ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                    : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
                }`}
              >
                {opt.label}
              </button>
            );
          })}
        </div>
      )}

      {compact ? (
        <section className="u5-m-card flex flex-col divide-y divide-[var(--u5-border)]">
          {filteredItems.length === 0 ? (
            <div className="py-10 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
              {tr("暂无匹配的连接记录")}
            </div>
          ) : (
            filteredItems.slice(0, 80).map((it) => (
              <button
                key={it.id}
                type="button"
                onClick={() => {
                  setSelectedId(it.id);
                  setFallbackItem(it);
                }}
                className="flex w-full items-center justify-between gap-2.5 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
              >
                <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]">
                  <HardwareGlyph kind={resolveGlyph(it)} size="xs" />
                </div>
                <div className="min-w-0 flex-1">
                  <div className="u5-mono flex items-center gap-1.5 text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                    <span className="min-w-0 truncate">
                      <TargetLabel text={flowTarget(it.host, it.port)} compact />
                    </span>
                    {it.status === "failed" && (
                      <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-bad)]" />
                    )}
                  </div>
                  <div className="mt-0.5 flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <span className="truncate">{it.clientName}</span>
                    {it.processName && (
                      <span className="shrink-0 rounded bg-[var(--u5-subtle)] px-1 text-[10px] text-[var(--u5-ink-2)]">
                        {it.processName}
                      </span>
                    )}
                    <span className="shrink-0">{it.method}</span>
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  <div className="flex flex-col items-end gap-1">
                    <span className={actionBadgeClass(it.action)}>{cleanPolicyGroupName(it.policy)}</span>
                    <span className="u5-mono flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {scope === "active" && it.downRateMbps >= 0.001 && (
                        <span className="font-medium text-[var(--u5-ok)]">↓{fmtCompactRate(it.downRateMbps)}</span>
                      )}
                      {scope === "active" && it.upRateMbps >= 0.001 && (
                        <span className="font-medium text-[var(--u5-blue)]">↑{fmtCompactRate(it.upRateMbps)}</span>
                      )}
                      <span>{fmtBytes(it.totalBytes)}</span>
                    </span>
                  </div>
                  <ChevronRight size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
                </div>
              </button>
            ))
          )}
        </section>
      ) : (
        <div className="overflow-x-auto">
          <table className="u5-table w-full table-fixed">
            <colgroup>
              <col style={{ width: "17%" }} />
              <col style={{ width: "24%" }} />
              <col style={{ width: "17%" }} />
              <col style={{ width: "18%" }} />
              <col style={{ width: "10%" }} />
              <col style={{ width: "8%" }} />
              <col style={{ width: "6%" }} />
            </colgroup>
            <thead>
              <tr>
                <th>
                  <button
                    type="button"
                    onClick={() => toggleSort("client")}
                    className={`inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                      sortBy === "client" ? "text-[var(--u5-ink)]" : ""
                    }`}
                  >
                    <span>{tr("终端 / 进程")}</span>
                    {sortBy === "client" && <span className="text-[10px]">{sortDir === "desc" ? "▾" : "▴"}</span>}
                  </button>
                </th>
                <th>
                  <button
                    type="button"
                    onClick={() => toggleSort("destination")}
                    className={`inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                      sortBy === "destination" ? "text-[var(--u5-ink)]" : ""
                    }`}
                  >
                    <span>{tr("目标地址")}</span>
                    {sortBy === "destination" && <span className="text-[10px]">{sortDir === "desc" ? "▾" : "▴"}</span>}
                  </button>
                </th>
                <th>{tr("命中规则")}</th>
                <th>
                  <button
                    type="button"
                    onClick={() => toggleSort("egress")}
                    className={`inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                      sortBy === "egress" ? "text-[var(--u5-ink)]" : ""
                    }`}
                  >
                    <span>{tr("策略链路")}</span>
                    {sortBy === "egress" && <span className="text-[10px]">{sortDir === "desc" ? "▾" : "▴"}</span>}
                  </button>
                </th>
                <th className="text-right">
                  <button
                    type="button"
                    onClick={() => toggleSort(scope === "active" ? "rate" : "time")}
                    className={`ml-auto inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                      sortBy === "rate" || sortBy === "downRate" || sortBy === "upRate" || sortBy === "time"
                        ? "text-[var(--u5-ink)]"
                        : ""
                    }`}
                  >
                    <span>
                      {scope === "recent"
                        ? tr("时间 / 耗时")
                        : sortBy === "downRate"
                          ? tr("下载速率")
                          : sortBy === "upRate"
                            ? tr("上传速率")
                            : tr("实时速率")}
                    </span>
                    {(sortBy === "rate" || sortBy === "downRate" || sortBy === "upRate" || sortBy === "time") && (
                      <span className="text-[10px]">{sortDir === "desc" ? "▾" : "▴"}</span>
                    )}
                  </button>
                </th>
                <th className="text-right">
                  <button
                    type="button"
                    onClick={() => toggleSort("total")}
                    className={`ml-auto inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                      sortBy === "total" ? "text-[var(--u5-ink)]" : ""
                    }`}
                  >
                    <span>{tr("流量")}</span>
                    {sortBy === "total" && <span className="text-[10px]">{sortDir === "desc" ? "▾" : "▴"}</span>}
                  </button>
                </th>
                <th className="text-right">{tr("操作")}</th>
              </tr>
            </thead>
            <tbody>
              {filteredItems.length === 0 ? (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-[var(--u5-ink-3)]">
                    {tr("暂无匹配的连接记录")}
                  </td>
                </tr>
              ) : (
                filteredItems.slice(0, 100).map((it) => {
                  const upstream = it.policyChain.length > 1 ? it.policyChain.slice(0, -1) : [];
                  return (
                    <tr
                      key={it.id}
                      tabIndex={0}
                      onClick={() => {
                        setSelectedId(it.id);
                        setFallbackItem(it);
                      }}
                      onKeyDown={(e) => {
                        if (e.target !== e.currentTarget) return;
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          setSelectedId(it.id);
                          setFallbackItem(it);
                        }
                      }}
                      className="group cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--u5-blue)]"
                    >
                      <td>
                        <div className="flex min-w-0 items-center gap-2">
                          <HardwareGlyph kind={resolveGlyph(it)} size="xs" />
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5">
                              <span className="truncate font-medium text-[var(--u5-ink)]">{it.clientName}</span>
                              {it.processName && (
                                <span
                                  className="shrink-0 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-1.5 py-0 text-[10px] font-medium text-[var(--u5-ink-2)]"
                                  title={it.processPath}
                                >
                                  {it.processName}
                                </span>
                              )}
                            </div>
                            <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                              {it.clientIp}
                            </div>
                          </div>
                        </div>
                      </td>

                      <td>
                        <div className="flex min-w-0 flex-col gap-0.5">
                          <div className="u5-mono flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
                            <span className="min-w-0 truncate">
                              <TargetLabel text={flowTarget(it.host, it.port)} />
                            </span>
                            {it.status === "failed" && (
                              <span className="u5-badge shrink-0 bg-[var(--u5-bad-soft)] px-1 py-0 text-[10px] text-[var(--u5-bad)]">
                                {tr("失败")}
                              </span>
                            )}
                          </div>
                          <div className="u5-mono flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                            <span>{it.method}</span>
                            {it.takeoverMode && <span>· {it.takeoverMode}</span>}
                            {it.timingRecords.length > 0 && (
                              <span>
                                · {Math.round(it.timingRecords.reduce((s, t) => s + t.ms, 0))}ms
                              </span>
                            )}
                          </div>
                        </div>
                      </td>

                      <td>
                        <div
                          className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"
                          title={it.rule || "FINAL"}
                        >
                          {it.rule || "FINAL"}
                        </div>
                      </td>

                      <td>
                        <div className="flex min-w-0 flex-wrap items-center gap-1">
                          {upstream.length > 0 && (
                            <span
                              className="max-w-[96px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]"
                              title={it.policyChain.map(cleanPolicyGroupName).join(" → ")}
                            >
                              {upstream.map(cleanPolicyGroupName).join(" → ")} →
                            </span>
                          )}
                          <span className={actionBadgeClass(it.action)}>{cleanPolicyGroupName(it.policy)}</span>
                        </div>
                      </td>

                      <td className="u5-mono whitespace-nowrap text-right">
                        {scope === "recent" ? (
                          <div className="flex flex-col items-end leading-tight">
                            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">{it.time || "—"}</span>
                            <span className="text-[11px] text-[var(--u5-ink-3)]">{fmtDuration(it.durationMs)}</span>
                          </div>
                        ) : it.downRateMbps >= 0.001 || it.upRateMbps >= 0.001 ? (
                          <div className="flex flex-col items-end leading-tight">
                            {it.downRateMbps >= 0.001 && (
                              <span className="font-medium text-[var(--u5-ok)]">↓ {fmtCompactRate(it.downRateMbps)}</span>
                            )}
                            {it.upRateMbps >= 0.001 && (
                              <span className="font-medium text-[var(--u5-blue)]">↑ {fmtCompactRate(it.upRateMbps)}</span>
                            )}
                          </div>
                        ) : (
                          <span className="text-[var(--u5-ink-3)]">—</span>
                        )}
                      </td>

                      <td
                        className="u5-mono whitespace-nowrap text-right"
                        title={`↓ ${fmtBytes(it.downBytes)} / ↑ ${fmtBytes(it.upBytes)}`}
                      >
                        <div className="font-medium text-[var(--u5-ink)]">{fmtBytes(it.totalBytes)}</div>
                      </td>

                      <td className="text-right">
                        {it.status === "active" ? (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              void handleTerminate(it.id);
                            }}
                            className="whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] transition-colors group-hover:text-[var(--u5-bad)] hover:bg-[var(--u5-bad-soft)] hover:text-[var(--u5-bad)]"
                          >
                            {tr("断开")}
                          </button>
                        ) : (
                          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] group-hover:text-[var(--u5-blue)]">
                            {tr("诊断")}
                          </span>
                        )}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      )}

      <SurgeRequestDetailModal
        item={selectedItem}
        closedFallback={selectedClosed}
        onClose={() => {
          setSelectedId(null);
          setFallbackItem(null);
        }}
        onTerminate={handleTerminate}
      />
    </div>
  );
}
