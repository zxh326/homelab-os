import { tr } from "../../i18n/index.ts";
import type { FanTelemetry, NetworkSnapshot, StorageDrive } from "../../types/network";
import { fmtGb, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";

export function HardwareSpecsCard({
  snap,
  fan,
  nvmeDrive,
  compact,
}: {
  snap: NetworkSnapshot;
  fan: FanTelemetry | undefined;
  nvmeDrive: StorageDrive | undefined;
  compact: boolean;
}) {
  const hasMem =
    typeof snap.router.memUsedGb === "number" &&
    typeof snap.router.memTotalGb === "number" &&
    snap.router.memTotalGb > 0;
  const memPct = hasMem ? Math.min(100, (snap.router.memUsedGb! / snap.router.memTotalGb!) * 100) : 0;

  const cpuPct = typeof snap.router.cpuLoadPct === "number" ? snap.router.cpuLoadPct : undefined;
  const diskPct =
    nvmeDrive && nvmeDrive.totalGb > 0 ? Math.min(100, (nvmeDrive.usedGb / nvmeDrive.totalGb) * 100) : 0;
  const diskAvailGb = nvmeDrive ? Math.max(0, nvmeDrive.totalGb - nvmeDrive.usedGb) : 0;

  const minRpm = (fan as (FanTelemetry & { minRpm?: number }) | undefined)?.minRpm ?? 1000;
  const maxRpm = (fan as (FanTelemetry & { maxRpm?: number }) | undefined)?.maxRpm ?? 4900;

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2 lg:gap-8 lg:border-t lg:border-[var(--u5-hairline)] lg:pt-6">
      {/* Left: Apple M4 compute, unified memory & Apple SSD */}
      <section className="u5-m-card flex flex-col gap-4 p-4 lg:gap-5 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
          <span className="u5-sec-title">{tr("算力、统一内存与本地存储")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {cpuPct !== undefined
              ? tr("CPU {0}%{1}", cpuPct.toFixed(1), typeof snap.router.load1 === "number" ? ` · Load ${snap.router.load1.toFixed(2)}` : "")
              : "—"}
          </span>
        </div>

        {/* CPU utilization bar */}
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-sm)]">
            <span className="font-medium text-[var(--u5-ink)]">{tr("Apple M4 (10 核 CPU)")}</span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {cpuPct !== undefined ? `${cpuPct.toFixed(1)}%` : "—"}
            </span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
            <div
              className="h-full rounded-full bg-[var(--u5-blue)] transition-[width] duration-300"
              style={{ width: `${Math.max(2, Math.min(100, cpuPct ?? 0))}%` }}
            />
          </div>
        </div>

        {/* Unified memory bar */}
        <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-sm)]">
            <span className="font-medium text-[var(--u5-ink)]">{tr("统一内存")}</span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {hasMem
                ? `${snap.router.memUsedGb!.toFixed(1)} / ${snap.router.memTotalGb!.toFixed(1)} GB (${memPct.toFixed(0)}%)`
                : "—"}
            </span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
            <div
              className="h-full rounded-full bg-[var(--u5-ok)] transition-[width] duration-300"
              style={{ width: `${Math.max(2, memPct)}%` }}
            />
          </div>
          {!compact && (
            <div className="u5-mono flex flex-wrap items-center justify-between gap-2 pt-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>
                {tr("Surge 活跃连接：")}
                <strong className="font-medium text-[var(--u5-ink)]">
                  {typeof snap.router.conntrackCount === "number" ? snap.router.conntrackCount.toLocaleString() : "—"}
                </strong>{" "}
                {tr("条")}
              </span>
              <span>
                {tr("连续运行：")}
                <strong className="font-medium text-[var(--u5-ink)]">{fmtUptimeZh(snap.router.uptimeSec)}</strong>
              </span>
            </div>
          )}
        </div>

        {/* Apple SSD bar */}
        {nvmeDrive && (
          <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
            <div className="flex items-center justify-between text-[length:var(--u5-fs-sm)]">
              <span className="font-medium text-[var(--u5-ink)]">{nvmeDrive.model || "Apple Fabric NVMe SSD"}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {fmtGb(nvmeDrive.usedGb)} / {fmtGb(nvmeDrive.totalGb)} ({diskPct.toFixed(0)}%)
              </span>
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
              <div
                className={`h-full rounded-full transition-[width] duration-300 ${
                  diskPct >= 88 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"
                }`}
                style={{ width: `${Math.max(2, diskPct)}%` }}
              />
            </div>
            <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>APFS · /</span>
              <span>{tr("可用 {0}", fmtGb(diskAvailGb))}</span>
            </div>
          </div>
        )}
      </section>

      {/* Right: Authentic Mac mini M4 platform specifications */}
      <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
          <span className="u5-sec-title">{tr("Mac mini (M4) 平台规格")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {snap.router.kernelVersion || "Darwin"}
          </span>
        </div>

        <dl className="grid grid-cols-1 gap-x-3 gap-y-2 text-[length:var(--u5-fs-sm)] min-[380px]:grid-cols-2 md:gap-x-6">
          {[
            [tr("芯片平台"), snap.router.cpuModel || "Apple M4 (10C)"],
            [tr("操作系统"), snap.router.osVersion || "macOS"],
            [tr("温控传感器"), "AppleSMC (IOKit)"],
            [tr("有线网卡"), "Apple Built-in GbE (en0)"],
            [tr("风扇区间"), `${minRpm} ~ ${maxRpm} RPM`],
            [tr("网关引擎"), snap.mihomo.version || "Surge Mac"],
            [tr("局域网地址"), snap.router.gatewayIp || "—"],
            [tr("代理内存"), snap.mihomo.memoryMb ? `${snap.mihomo.memoryMb.toFixed(1)} MB` : "—"],
          ].map(([label, value]) => (
            <div
              key={label}
              className="flex min-w-0 flex-col gap-1 border-b border-[var(--u5-hairline)] py-1.5 md:flex-row md:items-center md:justify-between md:gap-2"
            >
              <dt className="shrink-0 text-[var(--u5-ink-3)]">{label}</dt>
              <dd className="u5-mono font-medium text-[var(--u5-ink)] [overflow-wrap:anywhere] md:truncate">{value}</dd>
            </div>
          ))}
        </dl>
      </section>
    </div>
  );
}
