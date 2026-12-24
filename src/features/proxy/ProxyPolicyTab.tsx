import { tr } from "../../i18n/index.ts";
import { useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconRefresh as RefreshCw,
  IconSearch as Search,
  IconZap as Zap,
} from "../../components/v5/KubaiIcons";
import type { MihomoMode, NetworkSnapshot } from "../../types/network";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { fmtCount } from "../../lib/format";
import { latencyTextClass } from "../../lib/signalTone";
import { CapsuleSeg, MobileGlassHeader, OutlineSeg, SafeModePicker } from "../../components/v5/UniFiPrimitives";
import { cleanPolicyGroupName, isDirectTarget, type ProxySubTab } from "./ProxyHelpers";
import { PolicyGroupIcon } from "./PolicyGroupIcon";
import {
  explainSurgeRule,
  fetchSurgePolicies,
  resetSurgeGroupAuto,
  setSurgePolicyAvoid,
  type SurgeGroupKind,
  type SurgePoliciesResponse,
  type SurgePolicyGroupItem,
  type SurgePolicyOption,
  type SurgeRuleExplainResult,
} from "./surgeApi";

type PolicySubView = "groups" | "rules";

const KIND_BADGE_STYLE: Record<SurgeGroupKind, string> = {
  select: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]",
  smart: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]",
  fallback: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]",
  "load-balance": "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
  "url-test": "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]",
  subnet: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]",
};

const SECTION_META: Array<{ id: string; title: string; kinds: SurgeGroupKind[] }> = [
  { id: "select", title: tr("手动选择策略组"), kinds: ["select", "subnet"] },
  { id: "smart", title: tr("Smart 智能优选组"), kinds: ["smart", "url-test"] },
  { id: "auto", title: tr("Fallback / 负载均衡"), kinds: ["fallback", "load-balance"] },
];

function isAutoGroup(kind: SurgeGroupKind): boolean {
  return kind === "smart" || kind === "fallback" || kind === "load-balance" || kind === "url-test";
}

function fmtRelativeTime(tsMs: number): string {
  if (!tsMs) return tr("尚未测速");
  const sec = Math.max(0, Math.floor((Date.now() - tsMs) / 1000));
  if (sec < 10) return tr("刚刚");
  if (sec < 60) return tr("{0} 秒前", sec);
  const min = Math.floor(sec / 60);
  if (min < 60) return tr("{0} 分钟前", min);
  return tr("{0} 小时前", Math.floor(min / 60));
}

function NodeLatencyBadge({
  name,
  latencyMs,
  tcpMs,
  tested,
  error,
  showTcp = false,
}: {
  name: string;
  latencyMs: number;
  tcpMs?: number;
  tested: boolean;
  error?: string;
  showTcp?: boolean;
}) {
  if (isDirectTarget(name)) {
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ok)]">{tr("直连")}</span>;
  }
  if (/^REJECT/i.test(name.trim())) {
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">{tr("拦截")}</span>;
  }
  if (tested && (latencyMs <= 0 || error)) {
    return (
      <span
        className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]"
        title={error || tr("连接超时")}
      >
        {tr("超时")}
      </span>
    );
  }
  if (!tested || latencyMs <= 0) {
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">-</span>;
  }
  return (
    <span className="inline-flex items-baseline gap-1.5">
      <span className={`u5-mono text-[length:var(--u5-fs-sm)] font-medium ${latencyTextClass(latencyMs)}`}>
        {latencyMs} ms
      </span>
      {showTcp && tcpMs != null && tcpMs > 0 && (
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">TCP {tcpMs}</span>
      )}
    </span>
  );
}

function sortSurgeOptions(options: SurgePolicyOption[]): SurgePolicyOption[] {
  return [...options].sort((a, b) => {
    if (a.active !== b.active) return a.active ? -1 : 1;
    if (a.avoided !== b.avoided) return a.avoided ? 1 : -1;
    const aDirect = isDirectTarget(a.name);
    const bDirect = isDirectTarget(b.name);
    if (aDirect !== bDirect) return aDirect ? -1 : 1;
    const aFailed = a.tested && a.latencyMs <= 0 && !aDirect;
    const bFailed = b.tested && b.latencyMs <= 0 && !bDirect;
    if (aFailed !== bFailed) return aFailed ? 1 : -1;
    if (a.latencyMs > 0 && b.latencyMs > 0 && a.latencyMs !== b.latencyMs) {
      return a.latencyMs - b.latencyMs;
    }
    return a.name.localeCompare(b.name, "zh-CN");
  });
}

function SurgeNodeGrid({
  group,
  colsClass,
  switching,
  avoidBusy,
  onPickOption,
  onToggleAvoid,
}: {
  group: SurgePolicyGroupItem;
  colsClass: string;
  switching: boolean;
  avoidBusy: string | null;
  onPickOption: (groupName: string, optionName: string) => void;
  onToggleAvoid: (policyName: string, nextAvoid: boolean) => void;
}) {
  const sorted = useMemo(() => sortSurgeOptions(group.options), [group.options]);
  const supportsAvoid = isAutoGroup(group.kind);

  return (
    <div className={`grid min-w-0 gap-2.5 ${colsClass}`}>
      {sorted.map((opt) => {
        const isFailed = opt.tested && opt.latencyMs <= 0 && !isDirectTarget(opt.name) && !/^REJECT/i.test(opt.name);
        const canAvoid = supportsAvoid && !opt.isGroup && !isDirectTarget(opt.name) && !/^REJECT/i.test(opt.name);
        const canPick = !opt.active && !switching;

        return (
          <div
            key={opt.name}
            role="button"
            tabIndex={canPick ? 0 : -1}
            aria-pressed={opt.active}
            onClick={() => {
              if (canPick) onPickOption(group.name, opt.name);
            }}
            onKeyDown={(e) => {
              if (e.target !== e.currentTarget) return;
              if ((e.key === "Enter" || e.key === " ") && canPick) {
                e.preventDefault();
                onPickOption(group.name, opt.name);
              }
            }}
            title={
              opt.error
                ? `${opt.name} · ${opt.error}`
                : opt.resolvedLeaf && opt.resolvedLeaf !== opt.name
                  ? `${opt.name} → ${opt.resolvedLeaf}`
                  : opt.name
            }
            className={`group flex min-w-0 flex-col justify-between gap-2.5 rounded-[var(--u5-r-panel)] border px-3.5 py-3 text-left transition ${
              opt.active
                ? "border-[var(--u5-blue)] bg-[var(--u5-selected)]"
                : opt.avoided
                  ? "cursor-pointer border-[var(--u5-warn)]/45 bg-[var(--u5-warn-soft)]/35 opacity-80 hover:opacity-100"
                  : isFailed
                    ? "cursor-pointer border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 opacity-75 hover:opacity-100"
                    : "cursor-pointer border-[var(--u5-hairline)] bg-[var(--u5-surface)] hover:border-[var(--u5-blue)]/60 hover:bg-[var(--u5-hover)]"
            }`}
          >
            <div className="flex min-w-0 items-start justify-between gap-1.5">
              <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                {opt.isGroup && (
                  <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">{tr("组")}</span>
                )}
                {opt.avoided && (
                  <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">{tr("已避开")}</span>
                )}
                <span
                  className={`[overflow-wrap:anywhere] text-[length:var(--u5-fs-base)] font-medium ${
                    opt.active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"
                  }`}
                >
                  {cleanPolicyGroupName(opt.name)}
                </span>
              </div>
              {opt.active && <Check size={14} className="mt-0.5 shrink-0 text-[var(--u5-blue)]" />}
            </div>

            <div className="flex min-w-0 items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
              <span className="truncate text-[var(--u5-ink-3)]">
                {opt.resolvedLeaf && opt.resolvedLeaf !== opt.name
                  ? `→ ${cleanPolicyGroupName(opt.resolvedLeaf)}`
                  : opt.type || (isDirectTarget(opt.name) ? tr("本地出口") : tr("代理节点"))}
              </span>
              <div className="flex shrink-0 items-center gap-2">
                {canAvoid && (
                  <button
                    type="button"
                    disabled={avoidBusy === opt.name}
                    onClick={(e) => {
                      e.stopPropagation();
                      onToggleAvoid(opt.name, !opt.avoided);
                    }}
                    className={`rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[11px] font-medium transition ${
                      opt.avoided
                        ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)] hover:bg-[var(--u5-warn)]/20"
                        : "text-[var(--u5-ink-3)] opacity-0 group-hover:opacity-100 hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)] focus-visible:opacity-100"
                    }`}
                  >
                    {avoidBusy === opt.name ? "..." : opt.avoided ? tr("恢复") : tr("避开")}
                  </button>
                )}
                <NodeLatencyBadge
                  name={opt.resolvedLeaf || opt.name}
                  latencyMs={opt.latencyMs}
                  tcpMs={opt.tcpMs}
                  tested={opt.tested}
                  error={opt.error}
                  showTcp
                />
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}

function SurgeRulesAndExplainView({
  data,
  snap,
  compact,
  onInspectFlows,
}: {
  data: SurgePoliciesResponse | null;
  snap: NetworkSnapshot;
  compact: boolean;
  onInspectFlows?: (query: string) => void;
}) {
  const [target, setTarget] = useState("github.com");
  const [sourceIp, setSourceIp] = useState("");
  const [explaining, setExplaining] = useState(false);
  const [explainErr, setExplainErr] = useState("");
  const [explainRes, setExplainRes] = useState<SurgeRuleExplainResult | null>(null);

  const [ruleSort, setRuleSort] = useState<"hits" | "order">("hits");
  const [ruleQuery, setRuleQuery] = useState("");

  const onlineClients = useMemo(
    () => snap.clients.filter((c) => c.online && c.ip).slice(0, 20),
    [snap.clients],
  );

  const runExplain = async (overrideTarget?: string) => {
    const q = (overrideTarget ?? target).trim();
    if (!q || explaining) return;
    setExplaining(true);
    setExplainErr("");
    try {
      const resp = await explainSurgeRule(q, sourceIp || undefined);
      if (resp.ok && resp.result) {
        setExplainRes(resp.result);
      } else {
        setExplainErr(resp.error || tr("规则诊断失败"));
        setExplainRes(null);
      }
    } finally {
      setExplaining(false);
    }
  };

  const rules = data?.rules ?? [];
  const filteredRules = useMemo(() => {
    const q = ruleQuery.trim().toLowerCase();
    const list = q
      ? rules.filter(
          (r) =>
            r.rule.toLowerCase().includes(q) ||
            r.policy.toLowerCase().includes(q) ||
            r.type.toLowerCase().includes(q),
        )
      : rules;
    return [...list].sort((a, b) => {
      if (ruleSort === "hits") {
        if (b.hits !== a.hits) return b.hits - a.hits;
      }
      return a.order - b.order;
    });
  }, [rules, ruleQuery, ruleSort]);

  const maxHits = useMemo(() => Math.max(1, ...rules.map((r) => r.hits)), [rules]);

  return (
    <div className="flex min-w-0 flex-col gap-5">
      {/* Surge rule explain simulator */}
      <section className="flex flex-col gap-3.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="u5-sec-title">{tr("Surge 规则命中诊断")}</span>
            <span className="u5-badge u5-mono bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">rule explain</span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {["github.com", "openai.com", "apple.com", "bilibili.com"].map((sample) => (
              <button
                key={sample}
                type="button"
                onClick={() => {
                  setTarget(sample);
                  void runExplain(sample);
                }}
                className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 text-[var(--u5-ink-2)] transition hover:bg-[var(--u5-hover)] hover:text-[var(--u5-blue)]"
              >
                {sample}
              </button>
            ))}
          </div>
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            void runExplain();
          }}
          className="flex flex-col gap-2 sm:flex-row sm:items-center"
        >
          <div className="u5-search flex-1">
            <Search size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              placeholder={tr("输入域名或完整 URL，例如 api.openai.com / https://example.com")}
              aria-label={tr("诊断目标域名或 URL")}
            />
          </div>
          {onlineClients.length > 0 && (
            <select
              aria-label={tr("模拟来源设备")}
              value={sourceIp}
              onChange={(e) => setSourceIp(e.target.value)}
              className="h-9 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] outline-none focus:border-[var(--u5-blue)] sm:w-[190px]"
            >
              <option value="">{tr("来源：默认本机")}</option>
              {onlineClients.map((c) => (
                <option key={c.id} value={c.ip}>
                  {c.alias || c.name} ({c.ip})
                </option>
              ))}
            </select>
          )}
          <button type="submit" disabled={explaining || !target.trim()} className="u5-btn u5-btn-primary shrink-0">
            <Zap size={13} />
            <span>{explaining ? tr("诊断中...") : tr("模拟分流")}</span>
          </button>
        </form>

        {explainErr && (
          <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
            {explainErr}
          </div>
        )}

        {explainRes && (
          <div className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/65 p-3.5">
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
              <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("命中规则")}</div>
                <div className="u5-mono mt-1 break-all text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {explainRes.rule || "FINAL"}
                </div>
                {explainRes["rule-source"] && (
                  <div className="u5-mono mt-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {explainRes["rule-source"].file}:{explainRes["rule-source"].line}
                  </div>
                )}
              </div>

              <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("最终出口节点")}</div>
                <div className="mt-1 flex items-center gap-1.5">
                  <span
                    className={`u5-badge font-semibold ${
                      isDirectTarget(explainRes.final)
                        ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        : /^REJECT/i.test(explainRes.final)
                          ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                          : "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                    }`}
                  >
                    {cleanPolicyGroupName(explainRes.final || explainRes["rule-policy"])}
                  </span>
                  {explainRes["final-type"] && (
                    <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {explainRes["final-type"]}
                    </span>
                  )}
                </div>
                <div className="u5-mono mt-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("规则耗时 {0} ms", explainRes["duration-ms"].toFixed(2))}
                </div>
              </div>

              <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("策略决策链路")}</div>
                <div className="mt-1 flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
                  {explainRes.steps && explainRes.steps.length > 0 ? (
                    explainRes.steps.map((st, idx) => (
                      <span key={`${st.group}-${idx}`} className="inline-flex items-center gap-1">
                        {idx > 0 && <span className="text-[var(--u5-ink-3)]">→</span>}
                        <span
                          className="rounded bg-[var(--u5-subtle)] px-1.5 py-0.5 font-medium text-[var(--u5-ink)]"
                          title={`${st.type} · ${st.reason}`}
                        >
                          {cleanPolicyGroupName(st.group)}
                        </span>
                      </span>
                    ))
                  ) : (
                    <span className="font-medium text-[var(--u5-ink)]">
                      {cleanPolicyGroupName(explainRes["rule-policy"] || explainRes.final)}
                    </span>
                  )}
                  {explainRes.steps && explainRes.steps.length > 0 && (
                    <>
                      <span className="text-[var(--u5-ink-3)]">→</span>
                      <span className="font-semibold text-[var(--u5-blue)]">
                        {cleanPolicyGroupName(explainRes.final)}
                      </span>
                    </>
                  )}
                </div>
                {explainRes["matched-sub-rules"]?.length > 0 && (
                  <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {tr("子规则：{0}", explainRes["matched-sub-rules"].join(", "))}
                  </div>
                )}
              </div>
            </div>
          </div>
        )}
      </section>

      {/* Surge rule-usage table */}
      <section className="flex flex-col gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-center gap-2">
            <span className="u5-sec-title">{tr("Surge 生效规则与命中统计")}</span>
            <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
              {tr("{0} 条规则 · 累计命中 {1} 次", rules.length, fmtCount(data?.totalRuleHits ?? 0))}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <CapsuleSeg<"hits" | "order">
              value={ruleSort}
              onChange={setRuleSort}
              options={[
                { id: "hits", label: tr("按命中排行") },
                { id: "order", label: tr("按配置顺序") },
              ]}
            />
            <div className="u5-search w-full sm:w-[210px]">
              <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
              <input
                value={ruleQuery}
                onChange={(e) => setRuleQuery(e.target.value)}
                placeholder={tr("筛选规则或策略")}
                aria-label={tr("筛选规则或策略")}
              />
            </div>
          </div>
        </div>

        {compact ? (
          <ul className="divide-y divide-[var(--u5-hairline)]">
            {filteredRules.slice(0, 80).map((r) => (
              <li
                key={`${r.order}-${r.rule}`}
                onClick={() => onInspectFlows?.(r.pattern || r.type)}
                className="flex items-center justify-between gap-2 py-2.5 text-[length:var(--u5-fs-sm)]"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{r.type}</span>
                    {r.policy && (
                      <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                        {cleanPolicyGroupName(r.policy)}
                      </span>
                    )}
                  </div>
                  <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
                    {r.pattern || r.rule}
                  </div>
                </div>
                <span className="u5-mono shrink-0 font-semibold text-[var(--u5-ink)]">
                  {r.hits > 0 ? fmtCount(r.hits) : "—"}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <div className="overflow-x-auto">
            <table className="u5-table w-full table-fixed">
              <colgroup>
                <col style={{ width: "6%" }} />
                <col style={{ width: "16%" }} />
                <col style={{ width: "44%" }} />
                <col style={{ width: "16%" }} />
                <col style={{ width: "18%" }} />
              </colgroup>
              <thead>
                <tr>
                  <th>#</th>
                  <th>{tr("规则类型")}</th>
                  <th>{tr("匹配条件")}</th>
                  <th>{tr("指向策略")}</th>
                  <th className="text-right">{tr("命中次数")}</th>
                </tr>
              </thead>
              <tbody>
                {filteredRules.slice(0, 120).map((r) => {
                  const pct = r.hits > 0 ? Math.max(4, Math.min(100, (r.hits / maxHits) * 100)) : 0;
                  return (
                    <tr
                      key={`${r.order}-${r.rule}`}
                      onClick={() => onInspectFlows?.(r.pattern || r.type)}
                      className={onInspectFlows ? "cursor-pointer" : undefined}
                    >
                      <td className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{r.order}</td>
                      <td>
                        <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{r.type}</span>
                      </td>
                      <td className="u5-mono truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]" title={r.rule}>
                        {r.pattern || r.rule}
                      </td>
                      <td>
                        {r.policy ? (
                          <span
                            className={`u5-badge ${
                              isDirectTarget(r.policy)
                                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                                : /^REJECT/i.test(r.policy)
                                  ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                                  : "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            }`}
                          >
                            {cleanPolicyGroupName(r.policy)}
                          </span>
                        ) : (
                          <span className="text-[var(--u5-ink-3)]">—</span>
                        )}
                      </td>
                      <td className="text-right">
                        {r.hits > 0 ? (
                          <div className="flex items-center justify-end gap-2">
                            <div className="hidden h-1.5 w-16 overflow-hidden rounded-full bg-[var(--u5-subtle)] sm:block">
                              <div className="h-full rounded-full bg-[var(--u5-blue)]" style={{ width: `${pct}%` }} />
                            </div>
                            <span className="u5-mono min-w-[44px] font-semibold text-[var(--u5-ink)]">
                              {fmtCount(r.hits)}
                            </span>
                          </div>
                        ) : (
                          <span className="u5-mono text-[var(--u5-ink-3)]">—</span>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

interface ProxyPolicyTabProps {
  snap: NetworkSnapshot;
  compact: boolean;
  totalRules: number;
  busyAction: string | null;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onSelectProxy: (group: string, node: string) => Promise<void>;
  onRunDelayTest: (groupName?: string) => Promise<void>;
  onRunUpdateRules: () => Promise<void>;
  onInspectFlows?: (query: string) => void;
}

export function ProxyPolicyTab({
  snap,
  compact,
  busyAction,
  onSubTabChange,
  onChangeMode,
  onSelectProxy,
  onRunDelayTest,
  onRunUpdateRules,
  onInspectFlows,
}: ProxyPolicyTabProps) {
  const [subView, setSubView] = useState<PolicySubView>("groups");
  const [data, setData] = useState<SurgePoliciesResponse | null>(null);
  const [query, setQuery] = useState("");
  const [selectedName, setSelectedName] = useState<string>("");
  const [openGroups, setOpenGroups] = useState<Record<string, boolean>>({});
  const [switchingGroup, setSwitchingGroup] = useState<string | null>(null);
  const [avoidBusy, setAvoidBusy] = useState<string | null>(null);
  const [autoBusy, setAutoBusy] = useState<string | null>(null);

  const liveRefresh = useContext(LiveRefresh);
  const abortRef = useRef<AbortController | null>(null);

  const loadPolicies = useCallback(async () => {
    if (document.hidden) return;
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    const res = await fetchSurgePolicies(ctrl.signal);
    if (!ctrl.signal.aborted && res) {
      setData(res);
    }
  }, []);

  useEffect(() => {
    const stop = pollVisible(loadPolicies, () => abortRef.current?.abort(), 8000, liveRefresh);
    return () => stop();
  }, [loadPolicies, liveRefresh]);

  const groups = data?.groups ?? [];

  const filteredGroups = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return groups;
    return groups.filter(
      (g) =>
        g.name.toLowerCase().includes(q) ||
        g.selected.toLowerCase().includes(q) ||
        g.resolvedLeaf.toLowerCase().includes(q) ||
        g.options.some((o) => o.name.toLowerCase().includes(q)),
    );
  }, [groups, query]);

  useEffect(() => {
    if (filteredGroups.length === 0) return;
    if (!selectedName || !filteredGroups.some((g) => g.name === selectedName)) {
      setSelectedName(filteredGroups[0].name);
    }
  }, [filteredGroups, selectedName]);

  const activeGroup = useMemo(
    () => filteredGroups.find((g) => g.name === selectedName) ?? filteredGroups[0] ?? null,
    [filteredGroups, selectedName],
  );

  const activeFlowCount = useMemo(() => {
    if (!activeGroup) return 0;
    const gKey = activeGroup.name.toLowerCase();
    const leafKey = activeGroup.resolvedLeaf.toLowerCase();
    return snap.flows.filter((f) => {
      const e = f.egress.toLowerCase();
      return e === gKey || e === leafKey;
    }).length;
  }, [activeGroup, snap.flows]);

  const handlePickOption = async (groupName: string, optionName: string) => {
    if (switchingGroup) return;
    setSwitchingGroup(groupName);
    try {
      await onSelectProxy(groupName, optionName);
      await loadPolicies();
    } finally {
      setSwitchingGroup(null);
    }
  };

  const handleToggleAvoid = async (policyName: string, nextAvoid: boolean) => {
    if (avoidBusy) return;
    setAvoidBusy(policyName);
    try {
      await setSurgePolicyAvoid(policyName, nextAvoid);
      await loadPolicies();
    } finally {
      setAvoidBusy(null);
    }
  };

  const handleResetAuto = async (groupName: string) => {
    if (autoBusy) return;
    setAutoBusy(groupName);
    try {
      await resetSurgeGroupAuto(groupName);
      await loadPolicies();
    } finally {
      setAutoBusy(null);
    }
  };

  const handleRunDelayTest = async (groupName?: string) => {
    await onRunDelayTest(groupName);
    await loadPolicies();
  };

  if (compact) {
    return (
      <div className="flex w-full flex-col gap-3 px-4 py-2.5">
        <MobileGlassHeader
          title={tr("分流策略")}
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
          value="policy"
          onChange={onSubTabChange}
          options={[
            { id: "overview", label: tr("流向") },
            { id: "policy", label: tr("策略与节点") },
            { id: "flows", label: tr("实时连接") },
          ]}
        />

        <div className="flex items-center gap-2">
          <SafeModePicker mode={snap.mihomo.mode} compact onConfirmMode={(next) => void onChangeMode(next)} />
          <div className="u5-search u5-search-raised min-w-0 flex-1">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("搜索策略组或节点")}
              aria-label={tr("搜索策略组或节点")}
            />
          </div>
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void handleRunDelayTest()}
            className="u5-btn u5-btn-secondary shrink-0"
          >
            <Zap size={13} className={busyAction?.startsWith("delay") ? "animate-pulse text-[var(--u5-blue)]" : ""} />
            <span>{tr("测延迟")}</span>
          </button>
        </div>

        <CapsuleSeg<PolicySubView>
          className="w-full [&>button]:flex-1"
          value={subView}
          onChange={setSubView}
          options={[
            { id: "groups", label: tr("策略组 ({0})", groups.length) },
            { id: "rules", label: tr("规则与诊断 ({0})", data?.rules.length ?? 0) },
          ]}
        />

        {subView === "groups" ? (
          <section className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden">
            {filteredGroups.map((g) => {
              const isOpen = Boolean(openGroups[g.name]);
              return (
                <div key={g.name} className="flex flex-col">
                  <button
                    type="button"
                    aria-expanded={isOpen}
                    onClick={() => setOpenGroups((prev) => ({ ...prev, [g.name]: !prev[g.name] }))}
                    className="flex w-full items-center justify-between gap-2 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
                  >
                    <div className="flex min-w-0 flex-1 items-center gap-2.5">
                      <PolicyGroupIcon name={g.name} />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                            {cleanPolicyGroupName(g.name)}
                          </span>
                          <span className={`u5-badge text-[10px] ${KIND_BADGE_STYLE[g.kind]}`}>{g.typeLabel}</span>
                        </div>
                        <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {cleanPolicyGroupName(g.resolvedLeaf || g.selected)}
                        </div>
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      <NodeLatencyBadge
                        name={g.resolvedLeaf || g.selected}
                        latencyMs={g.latencyMs}
                        tested={g.tested}
                        error={g.error}
                      />
                      <ChevronRight
                        size={14}
                        className={`text-[var(--u5-ink-3)] transition-transform ${isOpen ? "rotate-90 text-[var(--u5-blue)]" : ""}`}
                      />
                    </div>
                  </button>
                  {isOpen && (
                    <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-3.5 py-3">
                      <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                        <span className="u5-mono truncate text-[var(--u5-ink-2)]">
                          {g.chain.map(cleanPolicyGroupName).join(" → ")}
                        </span>
                        {isAutoGroup(g.kind) && (
                          <button
                            type="button"
                            disabled={autoBusy === g.name}
                            onClick={() => void handleResetAuto(g.name)}
                            className="u5-btn u5-btn-secondary shrink-0 !h-7 !px-2 !text-[11px]"
                          >
                            {tr("恢复自动")}
                          </button>
                        )}
                      </div>
                      <SurgeNodeGrid
                        group={g}
                        colsClass="grid-cols-1"
                        switching={switchingGroup === g.name}
                        avoidBusy={avoidBusy}
                        onPickOption={(gn, on) => void handlePickOption(gn, on)}
                        onToggleAvoid={(pn, av) => void handleToggleAvoid(pn, av)}
                      />
                    </div>
                  )}
                </div>
              );
            })}
          </section>
        ) : (
          <SurgeRulesAndExplainView data={data} snap={snap} compact onInspectFlows={onInspectFlows} />
        )}
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden">
      {/* Left rail: Surge policy groups grouped by authentic Surge type */}
      <aside className="flex w-[328px] shrink-0 flex-col border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
        <div className="flex flex-col gap-2.5 border-b border-[var(--u5-hairline)] p-4">
          <CapsuleSeg<PolicySubView>
            className="w-full [&>button]:flex-1"
            value={subView}
            onChange={setSubView}
            options={[
              { id: "groups", label: tr("策略组 ({0})", groups.length) },
              { id: "rules", label: tr("规则与诊断") },
            ]}
          />

          <SafeModePicker mode={snap.mihomo.mode} onConfirmMode={(next) => void onChangeMode(next)} />

          <div className="flex items-center gap-2">
            <div className="u5-search min-w-0 flex-1">
              <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={tr("搜索策略组或节点")}
                aria-label={tr("搜索策略组或节点")}
              />
            </div>
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => void handleRunDelayTest()}
              className="u5-btn u5-btn-secondary shrink-0"
              title={tr("调用 Surge 测量全部节点真实延迟")}
            >
              <Zap size={13} className={busyAction?.startsWith("delay") ? "animate-pulse text-[var(--u5-blue)]" : ""} />
              <span>{busyAction === "delay" ? tr("测速中...") : tr("全量测延迟")}</span>
            </button>
          </div>

          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span className="u5-mono">{data?.version || snap.mihomo.version}</span>
            <span className="u5-mono">
              {tr("上次测速：{0}", fmtRelativeTime(data?.lastTestAt ?? 0))}
            </span>
          </div>
        </div>

        <div className="flex-1 overflow-y-auto px-2.5 py-2.5">
          {SECTION_META.map((sec) => {
            const secGroups = filteredGroups.filter((g) => sec.kinds.includes(g.kind));
            if (secGroups.length === 0) return null;
            return (
              <div key={sec.id} className="mb-3.5 last:mb-0">
                <div className="mb-1.5 flex items-center justify-between px-2 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                  <span>
                    {sec.title} ({secGroups.length})
                  </span>
                  <span>{tr("延迟")}</span>
                </div>
                <div className="flex flex-col gap-0.5">
                  {secGroups.map((g) => {
                    const isSelected = subView === "groups" && activeGroup?.name === g.name;
                    return (
                      <button
                        key={g.name}
                        type="button"
                        onClick={() => {
                          setSelectedName(g.name);
                          setSubView("groups");
                        }}
                        className={`flex w-full items-center justify-between gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-2 text-left transition ${
                          isSelected
                            ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                            : "text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
                        }`}
                      >
                        <div className="flex min-w-0 flex-1 items-center gap-2.5">
                          <PolicyGroupIcon name={g.name} active={isSelected} />
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5">
                              <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold">
                                {cleanPolicyGroupName(g.name)}
                              </span>
                              {g.avoided && g.avoided.length > 0 && (
                                <span className="u5-badge bg-[var(--u5-warn-soft)] px-1 py-0 text-[10px] text-[var(--u5-warn)]">
                                  {tr("避{0}", g.avoided.length)}
                                </span>
                              )}
                            </div>
                            <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                              {cleanPolicyGroupName(g.resolvedLeaf || g.selected)}
                            </div>
                          </div>
                        </div>
                        <div className="shrink-0">
                          <NodeLatencyBadge
                            name={g.resolvedLeaf || g.selected}
                            latencyMs={g.latencyMs}
                            tested={g.tested}
                            error={g.error}
                          />
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>
            );
          })}
          {filteredGroups.length === 0 && (
            <div className="py-10 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("未找到匹配的策略组")}
            </div>
          )}
        </div>
      </aside>

      {/* Right main pane */}
      <main className="flex min-w-0 flex-1 flex-col gap-5 overflow-y-auto px-6 py-5 lg:px-8">
        <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
          {subView === "groups" && activeGroup ? (
            <div className="flex min-w-0 flex-col gap-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <PolicyGroupIcon name={activeGroup.name} active />
                <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {cleanPolicyGroupName(activeGroup.name)}
                </span>
                <span className={`u5-badge ${KIND_BADGE_STYLE[activeGroup.kind]}`}>
                  {activeGroup.typeLabel}
                </span>
                <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                  {tr("{0}/{1} 可用", activeGroup.availableCount, activeGroup.totalCount)}
                </span>
                <NodeLatencyBadge
                  name={activeGroup.resolvedLeaf || activeGroup.selected}
                  latencyMs={activeGroup.latencyMs}
                  tcpMs={activeGroup.tcpMs}
                  tested={activeGroup.tested}
                  error={activeGroup.error}
                  showTcp
                />
              </div>
              <div className="u5-mono flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("当前链路：")}</span>
                <span className={isDirectTarget(activeGroup.resolvedLeaf) ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"}>
                  {switchingGroup === activeGroup.name
                    ? tr("正在切换...")
                    : activeGroup.chain.map(cleanPolicyGroupName).join(" → ") || cleanPolicyGroupName(activeGroup.selected)}
                </span>
              </div>
            </div>
          ) : (
            <div className="flex flex-col gap-1">
              <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {tr("Surge 分流规则与命中诊断")}
              </span>
              <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("{0} · {1} 条生效规则 · 累计命中 {2} 次", data?.version || snap.mihomo.version, data?.rules.length ?? 0, fmtCount(data?.totalRuleHits ?? 0))}
              </span>
            </div>
          )}

          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {subView === "groups" && activeGroup && isAutoGroup(activeGroup.kind) && (
              <button
                type="button"
                disabled={autoBusy === activeGroup.name}
                onClick={() => void handleResetAuto(activeGroup.name)}
                title={tr("清除手动覆盖，交回 Surge 自动优选")}
                className="u5-btn u5-btn-secondary"
              >
                <ChevronDown size={13} className="rotate-180" />
                <span>{autoBusy === activeGroup.name ? tr("恢复中...") : tr("恢复自动")}</span>
              </button>
            )}
            {subView === "groups" && activeGroup && (
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void handleRunDelayTest(activeGroup.name)}
                className="u5-btn u5-btn-secondary"
              >
                <Zap
                  size={13}
                  className={busyAction === `delay:${activeGroup.name}` ? "animate-pulse text-[var(--u5-blue)]" : ""}
                />
                <span>{busyAction === `delay:${activeGroup.name}` ? tr("测速中...") : tr("本组测延迟")}</span>
              </button>
            )}
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => void onRunUpdateRules()}
              title={tr("更新 Surge 外部规则与策略资源")}
              className="u5-btn u5-btn-secondary"
            >
              <RefreshCw size={13} className={busyAction === "rules" ? "animate-spin text-[var(--u5-blue)]" : ""} />
              <span>{tr("更新外部资源")}</span>
            </button>
          </div>
        </div>

        {subView === "groups" && activeGroup ? (
          <>
            <section className="flex flex-col gap-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="u5-sec-title">
                  {tr("候选节点 ({0})", activeGroup.options.length)}
                </span>
                {isAutoGroup(activeGroup.kind) && (
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {tr("点击卡片可临时指定节点，悬停可标记「避开」让自动优选跳过该节点")}
                  </span>
                )}
              </div>
              <SurgeNodeGrid
                group={activeGroup}
                colsClass="grid-cols-2 md:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5"
                switching={switchingGroup === activeGroup.name}
                avoidBusy={avoidBusy}
                onPickOption={(gn, on) => void handlePickOption(gn, on)}
                onToggleAvoid={(pn, av) => void handleToggleAvoid(pn, av)}
              />
            </section>

            {/* Compact Surge live group summary bar */}
            <section className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-3">
              <div className="flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-sm)]">
                <span className="font-medium text-[var(--u5-ink)]">
                  {tr("当前经过此策略组的活跃连接：")}
                  <span className="u5-mono ml-1 font-semibold text-[var(--u5-blue)]">{activeFlowCount}</span>
                </span>
                {activeGroup.avoided && activeGroup.avoided.length > 0 && (
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]">
                    {tr("已临时避开：{0}", activeGroup.avoided.map(cleanPolicyGroupName).join("、"))}
                  </span>
                )}
              </div>
              <div className="flex items-center gap-3">
                <button
                  type="button"
                  onClick={() => setSubView("rules")}
                  className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                >
                  {tr("规则诊断 →")}
                </button>
                {onInspectFlows && (
                  <button
                    type="button"
                    onClick={() => onInspectFlows(activeGroup.resolvedLeaf || activeGroup.name)}
                    className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
                  >
                    {tr("查看实时连接 →")}
                  </button>
                )}
              </div>
            </section>
          </>
        ) : (
          <SurgeRulesAndExplainView data={data} snap={snap} compact={false} onInspectFlows={onInspectFlows} />
        )}
      </main>
    </div>
  );
}
