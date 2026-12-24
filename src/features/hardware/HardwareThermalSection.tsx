import { tr } from "../../i18n/index.ts";
import type { FanTelemetry, NetworkSnapshot, StorageDrive } from "../../types/network";

export function HardwareThermalSection({
  snap,
  fan,
  nvmeDrive,
}: {
  snap: NetworkSnapshot;
  fan: FanTelemetry | undefined;
  nvmeDrive: StorageDrive | undefined;
  compact: boolean;
}) {
  const tempC = typeof snap.router.tempC === "number" && snap.router.tempC > 0 ? snap.router.tempC : undefined;
  const powerW = snap.router.cpuPowerW ?? snap.router.powerWatts;
  const rpm = fan?.rpm ?? snap.router.fanRpm;
  const minRpm = (fan as (FanTelemetry & { minRpm?: number }) | undefined)?.minRpm ?? 1000;
  const maxRpm = (fan as (FanTelemetry & { maxRpm?: number }) | undefined)?.maxRpm ?? 4900;

  const fanSpan = Math.max(1, maxRpm - minRpm);
  const fanPct =
    typeof rpm === "number" && rpm > 0
      ? Math.max(0, Math.min(100, Math.round(((rpm - minRpm) / fanSpan) * 100)))
      : 0;

  const tempPct =
    tempC !== undefined ? Math.max(4, Math.min(100, Math.round(((tempC - 25) / (100 - 25)) * 100))) : 0;

  const tempToneClass =
    tempC === undefined
      ? "text-[var(--u5-ink-3)]"
      : tempC >= 85
        ? "text-[var(--u5-bad)]"
        : tempC >= 70
          ? "text-[var(--u5-warn)]"
          : "text-[var(--u5-ok)]";

  const tempBarClass =
    tempC === undefined
      ? "bg-[var(--u5-ink-3)]"
      : tempC >= 85
        ? "bg-[var(--u5-bad)]"
        : tempC >= 70
          ? "bg-[var(--u5-warn)]"
          : "bg-[var(--u5-ok)]";

  const diskPct =
    nvmeDrive && nvmeDrive.totalGb > 0 ? Math.round((nvmeDrive.usedGb / nvmeDrive.totalGb) * 100) : undefined;

  return (
    <section className="u5-m-card flex flex-col gap-3.5 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="u5-sec-title">{tr("散热与风扇")}</span>
        <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
          {tr("AppleSMC · 系统自动温控")}
        </span>
      </div>

      <div className="grid grid-cols-4 divide-x divide-[var(--u5-border)] py-1 text-center">
        <div className="px-1">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("M4 核心")}</div>
          <div className={`u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-md)] font-semibold sm:text-[length:var(--u5-fs-lg)] ${tempToneClass}`}>
            {tempC !== undefined ? `${tempC.toFixed(1)}°C` : "—"}
          </div>
        </div>
        <div className="px-1">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("整机功耗")}</div>
          <div className="u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)] sm:text-[length:var(--u5-fs-lg)]">
            {typeof powerW === "number" && powerW > 0 ? `${powerW.toFixed(1)}W` : "—"}
          </div>
        </div>
        <div className="px-1">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("风扇转速")}</div>
          <div className="u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-blue)] sm:text-[length:var(--u5-fs-lg)]">
            {typeof rpm === "number" && rpm > 0 ? (
              <>
                {Math.round(rpm)}
                <span className="ml-0.5 text-[length:var(--u5-fs-xs)] font-medium opacity-80 sm:text-[length:var(--u5-fs-sm)]">
                  RPM
                </span>
              </>
            ) : (
              "—"
            )}
          </div>
        </div>
        <div className="px-1">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("系统盘")}</div>
          <div
            className={`u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-md)] font-semibold sm:text-[length:var(--u5-fs-lg)] ${
              diskPct === undefined
                ? "text-[var(--u5-ink-3)]"
                : diskPct >= 90
                  ? "text-[var(--u5-warn)]"
                  : "text-[var(--u5-ink)]"
            }`}
          >
            {diskPct !== undefined ? `${diskPct}%` : "—"}
          </div>
        </div>
      </div>

      {/* Read-only thermal & fan headroom bars */}
      <div className="flex flex-col gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-ink-2)]">{tr("风扇区间")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {typeof rpm === "number" && rpm > 0
                ? `${Math.round(rpm)} RPM (${fanPct === 0 ? tr("静音底速") : `${fanPct}%`})`
                : "—"}
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
            <div
              className="h-full rounded-full bg-[var(--u5-blue)] transition-all duration-300"
              style={{ width: `${Math.max(4, fanPct)}%` }}
            />
          </div>
          <div className="u5-mono flex items-center justify-between text-[11px] text-[var(--u5-ink-3)]">
            <span>{tr("{0} RPM 最低静音", minRpm)}</span>
            <span>{tr("{0} RPM 满速", maxRpm)}</span>
          </div>
        </div>

        <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-ink-2)]">{tr("芯片温度余量")}</span>
            <span className={`u5-mono font-medium ${tempToneClass}`}>
              {tempC !== undefined ? `${tempC.toFixed(1)} °C` : "—"}
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
            <div
              className={`h-full rounded-full transition-all duration-300 ${tempBarClass}`}
              style={{ width: `${tempPct}%` }}
            />
          </div>
          <div className="u5-mono flex items-center justify-between text-[11px] text-[var(--u5-ink-3)]">
            <span>25°C</span>
            <span>{tr("70°C 偏高")}</span>
            <span>{tr("100°C 上限")}</span>
          </div>
        </div>
      </div>
    </section>
  );
}
