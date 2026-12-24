import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import { IconEye as Eye, IconEyeOff as EyeOff } from "../../components/v5/KubaiIcons";
import type { NetworkSnapshot, SnapshotFreshness } from "../../types/network";
import type { PingProbeItem } from "../../engine/policy6Api";
import type { InfraOverviewResp } from "../hardware/infraApi";
import { IspCarrierLogo } from "../../components/IspCarrierLogo";
import { AppBrandIcon } from "../../components/v5/AppBrandIcon";
import { MacMiniChassis } from "../../components/MacMiniChassis";
import { CapsuleSeg, DualAreaChart, VendorLatencyGrid, fmtGb, fmtMbps, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";

export interface OverviewChartSeries {
  down: number[];
  up: number[];
  labels: string[];
  span: string;
}

export interface LiveAppItem {
  id: string;
  label: string;
  color: string;
  conns: number;
}

const WAN_IP_MASK_KEY = "hl-mask-wan-ip";

export function useWanIpHidden(): [boolean, () => void] {
  const [hidden, setHidden] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(WAN_IP_MASK_KEY) === "1";
    } catch {
      return false;
    }
  });
  const toggle = () => {
    setHidden((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(WAN_IP_MASK_KEY, next ? "1" : "0");
      } catch {
        // ignore storage errors
      }
      return next;
    });
  };
  return [hidden, toggle];
}

export function FreshnessBadge({ freshness }: { freshness: SnapshotFreshness }) {
  if (freshness !== "paused" && freshness !== "stale") return null;
  const isStale = freshness === "stale";
  return (
    <span
      role="status"
      aria-live="polite"
      className={`u5-badge ${
        isStale
          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
      }`}
    >
      <span
        className={`h-1.5 w-1.5 rounded-full ${
          isStale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ink-3)]"
        }`}
      />
      <span>{isStale ? tr("数据已过期") : tr("已暂停")}</span>
    </span>
  );
}

export function SmartCategoryIcon({ id, label }: { id: string; label: string }) {
  return <AppBrandIcon id={id} label={label} size={15} />;
}

export function IspHealthBar({
  timeline,
  emptyTone = "subtle",
}: {
  timeline: NetworkSnapshot["ispTimeline"];
  emptyTone?: "subtle" | "ok";
}) {
  if (timeline.length === 0) {
    return (
      <div
        className={`h-[6px] w-full rounded-full ${
          emptyTone === "ok" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-subtle)]"
        }`}
      />
    );
  }
  return (
    <div className="flex h-[6px] gap-[1.5px] overflow-hidden rounded-full">
      {timeline.map((slot, idx) => {
        const color =
          slot.status === "outage"
            ? "var(--u5-bad)"
            : slot.status === "degraded"
              ? "var(--u5-warn)"
              : slot.status === "minor"
                ? "var(--u5-ok-soft)"
                : slot.status === "unknown"
                  ? "var(--u5-border)"
                  : "var(--u5-ok)";
        const tip =
          slot.status === "unknown"
            ? tr("{0} 无采样", slot.hourLabel)
            : slot.status === "outage"
              ? slot.offlineSamples != null && slot.samples != null
                ? tr("{0} 线路故障 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples)
                : tr("{0} 线路故障", slot.hourLabel)
              : slot.status === "degraded"
                ? slot.offlineSamples
                  ? tr("{0} 线路波动 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples ?? "—")
                  : tr("{0} 延迟偏高 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs)
                : slot.status === "minor"
                  ? tr("{0} 瞬断 {1} 次 (峰值 {2}ms)", slot.hourLabel, slot.offlineSamples ?? 1, slot.latencyMs)
                  : tr("{0} 正常 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs);
        return <div key={idx} className="flex-1" title={tip} style={{ background: color }} />;
      })}
    </div>
  );
}

function formatPeakMbps(val: number): string {
  if (!Number.isFinite(val) || val < 0) return "—";
  if (val === 0) return "0 Mbps";
  if (val >= 1000) return `${(val / 1000).toFixed(2)} Gbps`;
  if (val >= 100) return `${val.toFixed(0)} Mbps`;
  if (val >= 1) return `${val.toFixed(1)} Mbps`;
  return `${Math.round(val * 1000)} Kbps`;
}

export function OverviewThroughputPanel({
  snap,
  chartSeries,
  total24hGb,
}: {
  snap: NetworkSnapshot;
  chartSeries: OverviewChartSeries;
  total24hGb: number;
}) {
  let maxUp = -1;
  for (const v of chartSeries.up) {
    if (Number.isFinite(v) && v >= 0 && v > maxUp) maxUp = v;
  }
  let maxDown = -1;
  for (const v of chartSeries.down) {
    if (Number.isFinite(v) && v >= 0 && v > maxDown) maxDown = v;
  }
  const hasPeak = maxUp >= 0 || maxDown >= 0;

  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("互联网实时吞吐")}</span>
          <FreshnessBadge freshness={snap.freshness} />
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {tr("24 小时总计")}{" "}<strong className="font-medium text-[var(--u5-ink)]">{fmtGb(total24hGb)}</strong>
          </span>
          <span className="u5-mono inline-flex items-center gap-3 text-[length:var(--u5-fs-sm)] font-medium">
            <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>
            <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
          </span>
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {hasPeak && (
            <span className="whitespace-nowrap">
              {tr("峰值 ↑ {0} / ↓ {1}", formatPeakMbps(maxUp), formatPeakMbps(maxDown))}
            </span>
          )}
          {chartSeries.span && <span className="whitespace-nowrap">{chartSeries.span}</span>}
        </div>
      </div>
      <div className="[&_.u5-mono>span:last-child>span:not(:last-child)]:!hidden">
        <DualAreaChart
          downSeries={chartSeries.down}
          upSeries={chartSeries.up}
          xLabels={chartSeries.labels}
          height={244}
        />
      </div>
    </section>
  );
}

export interface OverviewWanSidebarProps {
  snap: NetworkSnapshot;
  sidebarTab: "wan1" | "tailscale";
  onSidebarTabChange: (tab: "wan1" | "tailscale") => void;
  pings: PingProbeItem[] | null;
  infra?: InfraOverviewResp | null;
  upPorts: number;
  onlineCount: number;
  total24hGb: number;
  proxySharePct: number;
  usLatency: number | undefined;
  liveApps: LiveAppItem[];
  onOpenHardware: () => void;
  onOpenRadio: () => void;
  onOpenInfra?: () => void;
  onOpenClients: () => void;
  onOpenProxy: () => void;
  onOpenSpeed: () => void;
  onOpenEvents: () => void;
}

export function OverviewWanSection({
  snap,
  sidebarTab,
  onSidebarTabChange,
  pings,
  infra,
  upPorts,
  onlineCount,
  total24hGb,
  proxySharePct,
  usLatency,
  liveApps,
  onOpenHardware,
  onOpenRadio,
  onOpenInfra,
  onOpenClients,
  onOpenProxy,
  onOpenSpeed,
  onOpenEvents,
}: OverviewWanSidebarProps) {
  const routingItems =
    liveApps.length > 0
      ? liveApps.slice(0, 6)
      : snap.appTraffic.slice(0, 6).map((a) => ({
          id: a.id,
          label: a.name,
          color: "var(--u5-blue)",
          conns: a.connections,
        }));
  const [wanIpHidden, toggleWanIpHidden] = useWanIpHidden();

  return (
    <aside className="u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-4 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-5 py-4">
      <section className="flex flex-col gap-2.5">
        <button
          type="button"
          onClick={onOpenHardware}
          className="group flex flex-col items-center gap-1 pt-0.5 text-center"
          title={tr("查看硬件与物理网口")}
        >
          <div className="flex h-[132px] w-full items-center justify-center">
            <MacMiniChassis size={212} leads ports={snap.ports} online={snap.wanOnline} />
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("运行 {0}", fmtUptimeZh(snap.router.uptimeSec))}
          </span>
        </button>

        <div className="u5-mono grid grid-cols-3 gap-1 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2 py-1.5 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <button type="button" onClick={onOpenHardware} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{upPorts}/{snap.ports.length}</span>{" "}{tr("口")}
          </button>
          <button type="button" onClick={onOpenRadio} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{snap.apNodes.length}</span> AP
          </button>
          <button type="button" onClick={onOpenClients} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{onlineCount}</span>{" "}{tr("终端")}
          </button>
        </div>

        <CapsuleSeg
          className="w-full [&>button]:flex-1"
          value={sidebarTab}
          onChange={onSidebarTabChange}
          options={[
            { id: "wan1", label: "WAN1" },
            { id: "tailscale", label: "Tailscale" },
          ]}
        />

        {sidebarTab === "wan1" ? (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">WAN IPv4</span>
              <span className="flex min-w-0 items-center justify-end gap-1.5">
                <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                  {snap.router.wanIp ? (wanIpHidden ? "•••.•••.•••.•••" : snap.router.wanIp) : "-"}
                </span>
                {snap.router.wanIp && (
                  <button
                    type="button"
                    onClick={toggleWanIpHidden}
                    aria-label={wanIpHidden ? tr("显示公网 IP") : tr("隐藏公网 IP")}
                    title={wanIpHidden ? tr("显示公网 IP") : tr("隐藏公网 IP")}
                    className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-ink-3)] transition hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                  >
                    {wanIpHidden ? <EyeOff size={13} /> : <Eye size={13} />}
                  </button>
                )}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("IPv6 前缀")}</span>
              <span className="u5-mono truncate text-right text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                {snap.router.wanAddress?.ipv6Prefix || "-"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("CPU / 内存")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.cpuLoadPct === "number" ? `${snap.router.cpuLoadPct.toFixed(1)}%` : "—"}{" "}
                {typeof snap.router.memUsedGb === "number" && typeof snap.router.memTotalGb === "number"
                  ? `${snap.router.memUsedGb.toFixed(1)} / ${snap.router.memTotalGb.toFixed(1)} GB`
                  : "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("温度 / 功耗")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.tempC === "number" && snap.router.tempC > 0 ? `${Math.round(snap.router.tempC)}°C` : "—"}{" "}
                {typeof snap.router.cpuPowerW === "number" ? `${snap.router.cpuPowerW.toFixed(1)} W` : ""}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("代理内核")}</span>
              <button type="button" onClick={onOpenProxy} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-blue)] hover:underline">
                {tr("{0} {1} 连接", snap.mihomo.mode === "rule" ? tr("智能分流") : snap.mihomo.mode === "global" ? tr("全局代理") : tr("全部直连"), snap.mihomo.activeConnections)}
              </button>
            </div>
          </div>
        ) : (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("运行状态")}</span>
              <span className="whitespace-nowrap font-medium text-[var(--u5-ok)]">
                {snap.tailscale.online ? tr("子网网关在线") : tr("未启动")}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("宣告子网")}</span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.tailscale.subnet || "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("节点版本")}</span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.tailscale.version || "-"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("直连 / 中继")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {tr("{0} 直连 / {1} 中继", snap.tailscale.directPeers, snap.tailscale.relayPeers)}
              </span>
            </div>
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1.5">
            <IspCarrierLogo carrierId={snap.router.ispCarrierId} size={17} />
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {snap.router.ispDisplay || snap.router.ispName || tr("宽带接入")}
            </span>
          </div>
          <button type="button" onClick={onOpenSpeed} className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("测速")}
          </button>
        </div>

        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("24 小时流量")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {fmtGb(total24hGb)} <span className="text-[var(--u5-ink-3)]">{tr("({0}% 代理)", proxySharePct)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("实时速率")}</span>
            <span className="u5-mono inline-flex items-center gap-2 font-medium">
              <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>{" "}
              <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("峰值带宽")}</span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {snap.router.ispPeakMbps > 0 ? `↓ ${Math.round(snap.router.ispPeakMbps)}M` : "-"}
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1.5 pt-0.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="text-[var(--u5-ink-2)]">
              {tr("24h 线路健康")}{" "}
              <span className="u5-mono font-semibold text-[var(--u5-ok)]">
                {snap.wanUptime !== null ? `${snap.wanUptime.toFixed(2)}%` : snap.wanOnline ? "100%" : tr("离线")}
              </span>
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("重拨 {0}", typeof snap.router.wanAddress?.redials === "number" ? tr("{0} 次", snap.router.wanAddress.redials) : "—")}
            </span>
          </div>
          <IspHealthBar timeline={snap.ispTimeline} />
        </div>

        <VendorLatencyGrid
          pings={pings}
          fallbackDirectMs={snap.router.wan1LatencyMs}
          fallbackProxyMs={usLatency}
        />
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("智能分流托管")}</span>
          <button type="button" onClick={onOpenProxy} className="text-[length:var(--u5-fs-sm)] text-[var(--u5-blue)] hover:underline">
            {snap.mihomo.online ? tr("托管中") : tr("离线")}
          </button>
        </div>
        <div className="grid grid-cols-2 gap-x-2 gap-y-0.5">
          {routingItems.map((app) => (
            <button
              key={app.id}
              type="button"
              onClick={onOpenProxy}
              className="-mx-1.5 flex h-7 min-w-0 items-center gap-1.5 rounded-[var(--u5-r-xs)] px-1.5 text-left text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)] transition hover:bg-[var(--u5-hover)]"
            >
              <SmartCategoryIcon id={app.id} label={app.label} />
              <span className="truncate">{app.label}</span>
            </button>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("远程与组网")}</span>
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ok)]">
            {snap.tailscale.online ? tr("已接管") : tr("待机")}
          </span>
        </div>
        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">Tailscale</span>
            <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
              {snap.tailscale.online ? snap.tailscale.subnet || tr("在线") : tr("未连接")}
            </span>
          </div>
        </div>
      </section>

      {(infra?.nas?.enabled || infra?.pve?.enabled) && (
        <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("NAS 与宿主机")}</span>
            <button
              type="button"
              onClick={onOpenInfra ?? onOpenHardware}
              className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              {tr("详情")}
            </button>
          </div>
          <div className="flex flex-col gap-1 text-[length:var(--u5-fs-sm)]">
            {infra?.nas?.enabled && (() => {
              const nas = infra.nas;
              const dataVols = (nas.volumes ?? []).filter((v) => v.mount.startsWith("/vol"));
              const maxVol = (dataVols.length > 0 ? dataVols : nas.volumes ?? []).reduce(
                (a, b) => (b.usePct > a.usePct ? b : a),
                { mount: "", usePct: 0 } as { mount: string; usePct: number },
              );
              const maxTemp = (nas.disks ?? []).reduce((m, d) => (!d.virtual && d.tempC > m ? d.tempC : m), 0);
              return (
                <button
                  type="button"
                  onClick={onOpenInfra ?? onOpenHardware}
                  className="-mx-1.5 flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-left transition hover:bg-[var(--u5-hover)]"
                >
                  <span className="flex min-w-0 items-center gap-1.5 text-[var(--u5-ink-2)]">
                    <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${nas.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                    <span className="truncate">{nas.name || "NAS"}</span>
                  </span>
                  <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                    {nas.online
                      ? `${maxVol.mount ? `${maxVol.mount} ${Math.round(maxVol.usePct)}%` : `${nas.cpuPct.toFixed(0)}%`}${maxTemp > 0 ? ` · ${Math.round(maxTemp)}°C` : ""}`
                      : tr("离线")}
                  </span>
                </button>
              );
            })()}
            {infra?.pve?.enabled && (() => {
              const pve = infra.pve;
              return (
                <button
                  type="button"
                  onClick={onOpenInfra ?? onOpenHardware}
                  className="-mx-1.5 flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-left transition hover:bg-[var(--u5-hover)]"
                >
                  <span className="flex min-w-0 items-center gap-1.5 text-[var(--u5-ink-2)]">
                    <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${pve.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                    <span className="truncate">{pve.name || "PVE"}</span>
                  </span>
                  <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                    {pve.online
                      ? `VM ${pve.runningCount}/${pve.totalCount}${pve.pkgPowerW > 0 ? ` · ${pve.pkgPowerW.toFixed(0)}W` : ""}${pve.pkgTempC > 0 ? ` · ${Math.round(pve.pkgTempC)}°C` : ""}`
                      : tr("离线")}
                  </span>
                </button>
              );
            })()}
          </div>
        </section>
      )}

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("近期动态与告警")}</span>
          <button type="button" onClick={onOpenEvents} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("全部日志")}
          </button>
        </div>
        <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-sm)]">
          {(snap.systemEvents ?? []).slice(0, 3).length > 0 ? (
            (snap.systemEvents ?? []).slice(0, 3).map((ev, idx) => (
              <div key={ev.id || idx} className="flex items-center justify-between gap-2">
                <span
                  className={`truncate ${
                    ev.severity === "warning" || ev.severity === "critical"
                      ? "text-[var(--u5-warn)]"
                      : "text-[var(--u5-ink-2)]"
                  }`}
                >
                  {ev.message}
                </span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </div>
            ))
          ) : (
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("暂无未处理告警")}</div>
          )}
        </div>
      </section>
    </aside>
  );
}
