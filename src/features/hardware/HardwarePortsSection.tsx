import { tr } from "../../i18n/index.ts";
import { useState } from "react";
import type { EthernetPort, FanTelemetry, NetworkSnapshot } from "../../types/network";
import { DeviceIcon } from "../../components/DeviceIcon";
import type { Perspective } from "../../components/N150Chassis";
import { MacMiniChassis } from "../../components/MacMiniChassis";
import {
  DualAreaChart,
  InsetKeyValueRow,
  fmtCompactRate,
  fmtUptimeZh,
} from "../../components/v5/UniFiPrimitives";

// Linux reports counters at the gateway. On a LAN port the client is the sender of RX.
export function portDirections<T>(role: EthernetPort["role"], rx: T, tx: T) {
  return role === "LAN" ? { up: rx, down: tx } : { up: tx, down: rx };
}

// Keep the original peer (including its address) available for global search.
export function portPeerName(port: EthernetPort) {
  return port.connectedTo?.replace(/\s+\((?:\d{1,3}\.){3}\d{1,3}\)$/, "");
}

/** The picture of what a LAN port is plugged into. The WAN side is a line, not a device. */
function PortPeerIcon({ port, size }: { port: EthernetPort; size: number }) {
  if (port.role !== "LAN" || !port.connectedTo) return null;
  const ip = port.connectedTo.match(/\(((?:\d{1,3}\.){3}\d{1,3})\)$/)?.[1];
  return <DeviceIcon ip={ip} name={portPeerName(port)} size={size} />;
}

export function PortRates({ port }: { port: EthernetPort }) {
  const { up, down } = portDirections(port.role, port.rxMbps, port.txMbps);
  if (port.ratesValid === false) return <>—</>;
  return (
    <>
      <span className="whitespace-nowrap text-[var(--rate-up)]">↑ {fmtCompactRate(up)}</span>{" "}
      <span className="whitespace-nowrap text-[var(--rate-down)]">↓ {fmtCompactRate(down)}</span>
    </>
  );
}

export function HardwarePortsSection({
  snap,
  ports,
  activePort,
  activePortChart,
  fan: _fan,
  compact,
  onSelectPort,
}: {
  snap: NetworkSnapshot;
  ports: EthernetPort[];
  activePort: EthernetPort | undefined;
  activePortChart: { down: number[]; up: number[]; labels?: string[]; hasHistory: boolean };
  fan: FanTelemetry | undefined;
  compact: boolean;
  onSelectPort: (id: string) => void;
}) {
  const [chassisView, setChassisView] = useState<Perspective>("rear");

  const peakUp = activePortChart.up.length > 0 ? Math.max(...activePortChart.up) : 0;
  const peakDown = activePortChart.down.length > 0 ? Math.max(...activePortChart.down) : 0;
  const chartLabels =
    activePortChart.labels && activePortChart.labels.length >= 2
      ? activePortChart.labels
      : ["-12m", "-6m", tr("现在")];

  const rootDisk = snap.storage[0];
  const diskAvailGb = rootDisk ? Math.max(0, rootDisk.totalGb - rootDisk.usedGb) : 0;
  const diskUsedPct = rootDisk && rootDisk.totalGb > 0 ? Math.round((rootDisk.usedGb / rootDisk.totalGb) * 100) : 0;
  const fanRpm = snap.router.fanRpm ?? snap.router.fan?.rpm;

  return (
    <section className="u5-m-card flex flex-col gap-3.5 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
      {!compact && (
        <div className="flex flex-col gap-0.5">
          <span className="whitespace-nowrap text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {snap.router.model || "Apple Mac mini (M4)"}
          </span>
          <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {snap.router.cpuModel} / {snap.router.osVersion}
          </div>
        </div>
      )}

      <div className="u5-n150-stage relative flex h-[210px] w-full items-center justify-center overflow-hidden sm:h-[250px] lg:h-[260px]">
        <MacMiniChassis
          size={compact ? 220 : 280}
          view={chassisView}
          leads
          onCamera={(v) => {
            setChassisView(v);
          }}
          select={(id) => {
            const hit = ports.find((p) => p.id.toLowerCase() === id.toLowerCase());
            if (hit) onSelectPort(hit.id);
          }}
          ports={ports}
          online={snap.wanOnline}
        />
      </div>

      {/* Compact Mac mini M4 live hardware telemetry grid */}
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4 lg:grid-cols-2">
        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("M4 芯片温度")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {typeof snap.router.tempC === "number" && snap.router.tempC > 0 ? `${snap.router.tempC.toFixed(1)}°C` : "—"}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("整机功耗")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {typeof snap.router.cpuPowerW === "number" && snap.router.cpuPowerW > 0
              ? `${snap.router.cpuPowerW.toFixed(1)} W`
              : "—"}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("散热风扇")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {typeof fanRpm === "number" && fanRpm > 0 ? `${Math.round(fanRpm)} RPM` : "—"}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2.5">
          <div className="flex items-center justify-between gap-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{tr("系统盘剩余")}</span>
            {rootDisk && (
              <span className={`u5-mono ${diskUsedPct >= 85 ? "font-semibold text-[var(--u5-warn)]" : ""}`}>
                {diskUsedPct}%
              </span>
            )}
          </div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {rootDisk ? `${diskAvailGb.toFixed(1)} GB` : "—"}
          </div>
          {rootDisk && (
            <div className="u5-mono mt-0.5 text-[11px] text-[var(--u5-ink-3)]">
              {rootDisk.usedGb.toFixed(0)} / {rootDisk.totalGb.toFixed(0)} GB
            </div>
          )}
        </div>
      </div>

      {activePort && (
        <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3">
          {activePortChart.hasHistory ? (
            <>
              <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                <span className="font-medium text-[var(--u5-ink-2)]">{tr("en0 端口流量趋势")}</span>
                <span className="u5-mono flex items-center gap-2 text-[var(--u5-ink-3)]">
                  <span>{tr("峰值")}</span>
                  <span className="text-[var(--rate-up)]">↑ {fmtCompactRate(peakUp)}</span>
                  <span className="text-[var(--rate-down)]">↓ {fmtCompactRate(peakDown)}</span>
                </span>
              </div>
              <div className="[&_.u5-mono>span:last-child>span:first-child:not(:only-child)]:!hidden">
                <DualAreaChart
                  downSeries={activePortChart.down}
                  upSeries={activePortChart.up}
                  xLabels={chartLabels}
                  height={128}
                />
              </div>
            </>
          ) : (
            <div className="flex h-[128px] items-center justify-center rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("正在采集 en0 端口流量样本...")}
            </div>
          )}
        </div>
      )}
    </section>
  );
}

export function PortLinkTableSection({
  snap,
  ports,
  activePort,
  compact,
  onSelectPort,
}: {
  snap: NetworkSnapshot;
  ports: EthernetPort[];
  activePort: EthernetPort | undefined;
  compact: boolean;
  onSelectPort: (id: string) => void;
}) {
  return (
    <>
      {compact && (
        <section className="u5-m-card divide-y divide-[var(--u5-hairline)]">
          <InsetKeyValueRow label={tr("网关 IP")} value={snap.router.gatewayIp || "—"} copyValue={snap.router.gatewayIp} />
          <InsetKeyValueRow label={tr("外网 IP")} value={snap.router.wanIp || "—"} copyValue={snap.router.wanIp || undefined} />
          <InsetKeyValueRow label={tr("系统版本")} value={snap.router.osVersion || "—"} />
          <InsetKeyValueRow label={tr("运行时间")} value={fmtUptimeZh(snap.router.uptimeSec)} />
          <InsetKeyValueRow
            label={tr("内存占用")}
            value={
              typeof snap.router.memUsedGb === "number" && typeof snap.router.memTotalGb === "number" && snap.router.memTotalGb > 0
                ? `${Math.min(100, Math.round((snap.router.memUsedGb / snap.router.memTotalGb) * 100))}%`
                : "—"
            }
          />
          <InsetKeyValueRow
            label={tr("负载均值")}
            value={
              typeof snap.router.load1 === "number" && typeof snap.router.cpuLoadPct === "number"
                ? `${snap.router.load1.toFixed(2)} / ${snap.router.cpuLoadPct.toFixed(0)}%`
                : typeof snap.router.cpuLoadPct === "number"
                  ? `${snap.router.cpuLoadPct.toFixed(0)}%`
                  : "—"
            }
          />
        </section>
      )}

      <section className="hidden lg:block [container-type:inline-size]">
        <div className="mb-2 flex items-center justify-between">
          <span className="u5-sec-title">{tr("物理网口链路详情")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("{0}/{1} 口在线", ports.filter((p) => p.status.startsWith("up")).length, ports.length)}
          </span>
        </div>
        <table className="u5-table u5-port-links whitespace-nowrap">
          <thead>
            <tr>
              <th>{tr("端口")}</th>
              <th>{tr("角色与对端")}</th>
              <th>{tr("协商速率")}</th>
              <th className="text-right">{tr("实时速率")}</th>
              <th className="text-right">{tr("错包")}</th>
            </tr>
          </thead>
          <tbody>
            {ports.map((p) => (
              <tr
                key={p.id}
                onClick={() => onSelectPort(p.id)}
                className={`cursor-pointer ${activePort?.id === p.id ? "bg-[var(--u5-blue-soft)]/50" : ""}`}
              >
                <td className="u5-mono font-semibold uppercase">{p.id}</td>
                <td className="w-full">
                  <div className="flex items-center gap-1.5">
                    <span className="font-medium text-[var(--u5-ink)]">{p.role}</span>
                    <PortPeerIcon port={p} size={20} />
                    <span className="w-0 flex-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]" title={portPeerName(p)}>
                      {portPeerName(p) || tr("未接入")}
                    </span>
                  </div>
                </td>
                <td className="u5-mono">
                  {p.status === "up-2.5g" ? (
                    <span className="font-medium text-[var(--u5-ink)]">2.5G Full</span>
                  ) : p.status === "up-1g" ? (
                    <span className="text-[var(--u5-ink)]">1G Full</span>
                  ) : (
                    <span className="text-[var(--u5-ink-3)]">{tr("未连接")}</span>
                  )}
                </td>
                <td className="u5-mono text-right [&>span]:inline-block [&>span]:min-w-[4.5em]">
                  {p.status.startsWith("up") ? <PortRates port={p} /> : "—"}
                </td>
                <td
                  className={`u5-mono text-right ${
                    p.crcErrors > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"
                  }`}
                >
                  {p.crcErrors}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </>
  );
}
