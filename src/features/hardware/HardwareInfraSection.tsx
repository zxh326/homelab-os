import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  IconCheck as Check,
  IconContainer as ContainerIcon,
  IconCopy as Copy,
  IconHardDrive as HardDrive,
  IconRefresh as RefreshCw,
  IconServer as Server,
} from "../../components/v5/KubaiIcons";
import { CapsuleSeg, DualAreaChart, fmtMbps, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";
import { pollVisible } from "../../engine/visiblePolling";
import {
  fetchInfraOverview,
  refreshInfraOverview,
  type InfraOverviewResp,
  type NASDisk,
  type NASSnapshot,
  type PVESnapshot,
} from "./infraApi";

type NodeScope = "all" | "nas" | "pve";

function fmtStorageBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const tb = bytes / 1099511627776; // TiB matches df -h
  if (tb >= 1) return `${tb >= 10 ? tb.toFixed(1) : tb.toFixed(2)} TB`;
  const gb = bytes / 1073741824;
  if (gb >= 1) return `${gb >= 100 ? gb.toFixed(0) : gb.toFixed(1)} GB`;
  return `${Math.round(bytes / 1048576)} MB`;
}

function fmtDiskCapacity(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "—";
  const tb = bytes / 1e12;
  if (tb >= 0.9) return `${tb >= 10 ? tb.toFixed(0) : tb.toFixed(1)} TB`;
  return `${Math.round(bytes / 1e9)} GB`;
}

function fmtMBs(v: number): string {
  if (!Number.isFinite(v) || v <= 0.005) return "0 MB/s";
  if (v >= 100) return `${v.toFixed(0)} MB/s`;
  if (v >= 1) return `${v.toFixed(1)} MB/s`;
  return `${Math.round(v * 1024)} KB/s`;
}

function fmtHours(hours?: number): string {
  if (!hours || hours <= 0) return "—";
  const days = Math.floor(hours / 24);
  if (days >= 365) return `${(days / 365).toFixed(1)} 年 (${hours.toLocaleString()}h)`;
  if (days >= 1) return `${days} 天 (${hours.toLocaleString()}h)`;
  return `${hours}h`;
}

function tempTone(c: number, warnAt = 48, badAt = 58): string {
  if (!c || c <= 0) return "text-[var(--u5-ink-3)]";
  if (c >= badAt) return "text-[var(--u5-bad)]";
  if (c >= warnAt) return "text-[var(--u5-warn)]";
  return "text-[var(--u5-ok)]";
}

function pctBarTone(pct: number, warnAt = 80, badAt = 92): string {
  if (pct >= badAt) return "bg-[var(--u5-bad)]";
  if (pct >= warnAt) return "bg-[var(--u5-warn)]";
  return "bg-[var(--u5-blue)]";
}

function CopyCmdHint({ label, cmd }: { label: string; cmd: string }) {
  const [copied, setCopied] = useState(false);
  const onCopy = () => {
    void navigator.clipboard?.writeText(cmd).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    });
  };
  return (
    <div className="flex flex-col gap-2 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-3.5 py-2.5 text-[length:var(--u5-fs-xs)]">
      <div className="flex items-center justify-between gap-2">
        <span className="font-medium text-[var(--u5-ink-2)]">{label}</span>
        <button
          type="button"
          onClick={onCopy}
          className="inline-flex shrink-0 items-center gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 py-0.5 font-medium text-[var(--u5-blue)] transition hover:bg-[var(--u5-hover)]"
        >
          {copied ? <Check size={12} /> : <Copy size={12} />}
          <span>{copied ? tr("已复制") : tr("复制命令")}</span>
        </button>
      </div>
      <code className="u5-mono block overflow-x-auto whitespace-nowrap text-[11px] text-[var(--u5-ink-3)]">
        {cmd}
      </code>
    </div>
  );
}

function DiskRow({ disk }: { disk: NASDisk }) {
  const isStandby = Boolean(disk.standby || disk.smart?.powerMode === "standby");
  const hasSmart = Boolean(disk.smart?.available);
  const badSectors = (disk.smart?.reallocated ?? 0) + (disk.smart?.pendingSectors ?? 0) + (disk.smart?.uncorrectable ?? 0);
  const isNvme = disk.name.startsWith("nvme");

  return (
    <div className="flex flex-col gap-2 border-b border-[var(--u5-hairline)] py-3 last:border-b-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <HardDrive size={15} className="shrink-0 text-[var(--u5-ink-3)]" />
          <span className="u5-mono shrink-0 font-semibold text-[var(--u5-ink)]">/dev/{disk.name}</span>
          <span className="truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {disk.model || (disk.rotational ? "HDD" : "SSD")}
          </span>
          {disk.raidArray && (
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{disk.raidArray}</span>
          )}
        </div>

        <div className="u5-mono flex shrink-0 items-center gap-2 text-[length:var(--u5-fs-xs)]">
          <span className="text-[var(--u5-ink-2)]">{fmtDiskCapacity(disk.sizeBytes)}</span>
          {isStandby ? (
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("休眠中")}</span>
          ) : disk.tempC > 0 ? (
            <span className={`font-semibold ${tempTone(disk.tempC, isNvme ? 58 : 46, isNvme ? 72 : 55)}`}>
              {Math.round(disk.tempC)}°C
            </span>
          ) : (
            <span className="text-[var(--u5-ink-3)]">—</span>
          )}
          {hasSmart && (
            <span
              className={`u5-badge ${
                !disk.smart.passed || badSectors > 0 || (disk.smart.mediaErrors ?? 0) > 0
                  ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                  : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
              }`}
            >
              {!disk.smart.passed ? tr("SMART 异常") : badSectors > 0 ? tr("坏道 {0}", badSectors) : tr("SMART 良好")}
            </span>
          )}
        </div>
      </div>

      <div className="u5-mono flex flex-wrap items-center justify-between gap-x-4 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
          <span>
            {tr("读")} <strong className="font-medium text-[var(--rate-down)]">{fmtMBs(disk.readMBs)}</strong>
          </span>
          <span>
            {tr("写")} <strong className="font-medium text-[var(--rate-up)]">{fmtMBs(disk.writeMBs)}</strong>
          </span>
          {disk.iops > 0 && <span>{Math.round(disk.iops)} IOPS</span>}
        </div>

        {hasSmart && (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
            {disk.smart.powerOnHours ? <span>{tr("通电")} {fmtHours(disk.smart.powerOnHours)}</span> : null}
            {isNvme && typeof disk.smart.wearPct === "number" && (
              <span>
                {tr("损耗")} <strong className="font-medium text-[var(--u5-ink-2)]">{disk.smart.wearPct}%</strong>
              </span>
            )}
            {isNvme && typeof disk.smart.sparePct === "number" && disk.smart.sparePct > 0 && (
              <span>{tr("备用")} {disk.smart.sparePct}%</span>
            )}
            {isNvme && (disk.smart.dataWrittenTb ?? 0) > 0 && (
              <span>{tr("写入")} {disk.smart.dataWrittenTb} TB</span>
            )}
            {!isNvme && disk.smart.powerCycles ? <span>{tr("启停")} {disk.smart.powerCycles}</span> : null}
          </div>
        )}
      </div>
    </div>
  );
}

function NASSection({ nas }: { nas: NASSnapshot }) {
  const physicalDisks = (nas.disks ?? []).filter((d) => !d.virtual);
  const runningContainers = (nas.containers ?? []).filter((c) => c.running).length;
  const histDown = (nas.history ?? []).map((p) => p.diskReadMBs ?? 0);
  const histUp = (nas.history ?? []).map((p) => p.diskWriteMBs ?? 0);
  const histLabels =
    nas.history.length >= 2
      ? [nas.history[0].label, nas.history[Math.floor(nas.history.length / 2)].label, tr("现在")]
      : [];

  return (
    <section className="u5-m-card flex flex-col gap-5 p-4 lg:!rounded-[var(--u5-r-panel)] lg:border lg:border-[var(--u5-hairline)] lg:bg-[var(--u5-surface)] lg:p-6 lg:!shadow-none">
      {/* Node Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
        <div className="flex min-w-0 items-center gap-3">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[var(--u5-r-panel)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
            <HardDrive size={20} />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {nas.name || "NAS"}
              </h2>
              <span
                className={`u5-badge ${
                  nas.online
                    ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                    : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                }`}
              >
                <span
                  className={`h-1.5 w-1.5 rounded-full ${nas.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`}
                />
                {nas.online ? tr("在线") : tr("离线")}
              </span>
              {nas.gpuTempC ? (
                <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                  i915 {Math.round(nas.gpuTempC)}°C
                </span>
              ) : null}
            </div>
            <div className="u5-mono mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{nas.os || "Linux NAS"}</span>
              <span>·</span>
              <span>{nas.host}</span>
              {nas.uptimeSec > 0 && (
                <>
                  <span>·</span>
                  <span>{tr("运行 {0}", fmtUptimeZh(nas.uptimeSec))}</span>
                </>
              )}
            </div>
          </div>
        </div>

        <div className="u5-mono flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>Load {nas.load1.toFixed(2)} / {nas.load5.toFixed(2)}</span>
          {nas.nicName && <span>NIC {nas.nicName}</span>}
        </div>
      </div>

      {!nas.online ? (
        <div className="rounded-[var(--u5-r-panel)] bg-[var(--u5-bad-soft)] px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          {tr("无法通过 SSH 连接到 NAS ({0})：{1}", nas.host, nas.error || tr("连接超时"))}
        </div>
      ) : (
        <>
          {/* 4-column KPI strip matching HardwareThermalSection */}
          <div className="grid grid-cols-2 gap-y-3 divide-x divide-[var(--u5-border)] py-1 text-center sm:grid-cols-4">
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("CPU ({0} vCPU)", nas.vcpus || 4)}
              </div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {nas.cpuPct.toFixed(1)}%
              </div>
            </div>
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("内存使用")}</div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {nas.memUsedGb.toFixed(1)}
                <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">
                  /{nas.memTotalGb.toFixed(1)}G
                </span>
              </div>
            </div>
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("磁盘实时 I/O")}</div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold sm:text-[length:var(--u5-fs-lg)]">
                <span className="text-[var(--rate-down)]">R {fmtMBs(nas.totalReadMBs)}</span>
                <span className="mx-1 text-[var(--u5-ink-3)]">/</span>
                <span className="text-[var(--rate-up)]">W {fmtMBs(nas.totalWriteMBs)}</span>
              </div>
            </div>
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("网卡吞吐")}</div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold sm:text-[length:var(--u5-fs-lg)]">
                <span className="text-[var(--rate-down)]">↓ {fmtMbps(nas.rxMbps)}</span>
                <span className="mx-1 text-[var(--u5-ink-3)]">/</span>
                <span className="text-[var(--rate-up)]">↑ {fmtMbps(nas.txMbps)}</span>
              </div>
            </div>
          </div>

          {/* 2-column body: Left Volumes/RAID/Shares, Right Physical Disks/SMART */}
          <div className="grid grid-cols-1 gap-6 border-t border-[var(--u5-hairline)] pt-5 lg:grid-cols-12">
            {/* Left 5 cols */}
            <div className="flex flex-col gap-5 lg:col-span-5">
              {/* Storage Volumes */}
              <div className="flex flex-col gap-3">
                <div className="flex items-center justify-between">
                  <span className="u5-sec-title">{tr("存储池与挂载卷")}</span>
                  <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {tr("{0} 个卷", nas.volumes.length)}
                  </span>
                </div>
                <div className="flex flex-col gap-3">
                  {nas.volumes.map((v) => (
                    <div key={v.mount} className="flex flex-col gap-1.5">
                      <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
                        <div className="flex items-center gap-2">
                          <span className="u5-mono font-semibold text-[var(--u5-ink)]">{v.mount}</span>
                          <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{v.fsType}</span>
                        </div>
                        <span className="u5-mono text-[var(--u5-ink-2)]">
                          {fmtStorageBytes(v.usedBytes)} / {fmtStorageBytes(v.totalBytes)} ({v.usePct.toFixed(0)}%)
                        </span>
                      </div>
                      <div className="h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                        <div
                          className={`h-full rounded-full transition-[width] duration-300 ${pctBarTone(v.usePct, 82, 92)}`}
                          style={{ width: `${Math.max(2, Math.min(100, v.usePct))}%` }}
                        />
                      </div>
                      <div className="u5-mono flex items-center justify-between text-[11px] text-[var(--u5-ink-3)]">
                        <span className="truncate">{v.device}</span>
                        <span className="shrink-0">{tr("可用 {0}", fmtStorageBytes(v.availBytes))}</span>
                      </div>
                    </div>
                  ))}
                </div>
              </div>

              {/* RAID Arrays */}
              {nas.arrays.length > 0 && (
                <div className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-4">
                  <span className="u5-sec-title">{tr("软阵列状态 (mdadm)")}</span>
                  <div className="flex flex-col gap-2">
                    {nas.arrays.map((arr) => (
                      <div
                        key={arr.name}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] px-3 py-2 text-[length:var(--u5-fs-sm)]"
                      >
                        <div className="flex items-center gap-2">
                          <span className="u5-mono font-semibold text-[var(--u5-ink)]">{arr.name}</span>
                          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                            {arr.detail}
                          </span>
                        </div>
                        <div className="flex items-center gap-2">
                          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                            {arr.members.join(", ")}
                          </span>
                          <span
                            className={`u5-badge ${
                              arr.healthy
                                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                                : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                            }`}
                          >
                            {arr.healthy ? tr("健康") : arr.state === "recovering" ? tr("重建 {0}%", arr.syncPct) : tr("降级")}
                          </span>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* Active SMB / NFS Clients */}
              <div className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-4">
                <div className="flex items-center justify-between">
                  <span className="u5-sec-title">{tr("活跃文件共享 (SMB / NFS)")}</span>
                  <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {tr("{0} 个客户端", nas.shares.length)}
                  </span>
                </div>
                {nas.shares.length === 0 ? (
                  <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {tr("当前暂无活跃 SMB / NFS 会话")}
                  </div>
                ) : (
                  <div className="flex flex-wrap gap-2">
                    {nas.shares.map((sh) => (
                      <div
                        key={`${sh.protocol}-${sh.ip}`}
                        className="inline-flex items-center gap-1.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-2.5 py-1 text-[length:var(--u5-fs-xs)]"
                      >
                        <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">{sh.protocol}</span>
                        <span className="font-medium text-[var(--u5-ink)]">{sh.name || sh.ip}</span>
                        {sh.name && <span className="u5-mono text-[var(--u5-ink-3)]">{sh.ip}</span>}
                        {sh.conns > 1 && <span className="u5-mono text-[var(--u5-ink-3)]">×{sh.conns}</span>}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>

            {/* Right 7 cols: Physical Disks + SMART + Disk IO Trend */}
            <div className="flex flex-col gap-4 lg:col-span-7">
              <div className="flex items-center justify-between">
                <span className="u5-sec-title">{tr("物理硬盘与 SMART 体检")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("{0} 块物理盘", physicalDisks.length)}
                </span>
              </div>

              <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] px-3.5 py-1">
                {physicalDisks.length > 0 ? (
                  physicalDisks.map((d) => <DiskRow key={d.name} disk={d} />)
                ) : (
                  <div className="py-4 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                    {tr("未检测到物理机械硬盘")}
                  </div>
                )}
              </div>

              {nas.smartPermissionNeeded && (
                <CopyCmdHint
                  label={tr("在 NAS 上执行一次只读放行即可自动显示 SMART 坏道与通电时长（-n standby 不唤醒休眠盘）：")}
                  cmd={`echo 'admin ALL=(root) NOPASSWD: /usr/sbin/smartctl -n standby -H -A -j /dev/*' | sudo tee /etc/sudoers.d/homelab-smart && sudo chmod 440 /etc/sudoers.d/homelab-smart`}
                />
              )}

              {histDown.length >= 2 && (
                <div className="flex flex-col gap-1.5 pt-1">
                  <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                    <span className="font-medium text-[var(--u5-ink-2)]">{tr("近期磁盘吞吐趋势 (MB/s)")}</span>
                    <span className="u5-mono text-[var(--u5-ink-3)]">
                      <span className="text-[var(--rate-down)]">● {tr("读取")}</span>{" "}
                      <span className="ml-2 text-[var(--rate-up)]">● {tr("写入")}</span>
                    </span>
                  </div>
                  <DualAreaChart
                    downSeries={histDown}
                    upSeries={histUp}
                    xLabels={histLabels}
                    height={92}
                  />
                </div>
              )}
            </div>
          </div>

          {/* Docker Containers section */}
          <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <ContainerIcon size={16} className="text-[var(--u5-ink-3)]" />
                <span className="u5-sec-title">{tr("NAS 容器服务 (Docker)")}</span>
              </div>
              {nas.dockerAvailable && (
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("运行中 {0} / {1}", runningContainers, nas.containers.length)}
                </span>
              )}
            </div>

            {nas.dockerPermissionNeeded ? (
              <CopyCmdHint
                label={tr("将 SSH 用户加入 docker 组后即可自动展示所有容器状态（需重新连接 SSH 会话生效）：")}
                cmd="sudo usermod -aG docker admin"
              />
            ) : nas.containers.length === 0 ? (
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("当前未检测到 Docker 容器")}
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
                {nas.containers.map((c) => (
                  <div
                    key={c.id}
                    className="flex flex-col gap-1 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] px-3 py-2.5 transition hover:bg-[var(--u5-hover)]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span
                          className={`h-2 w-2 shrink-0 rounded-full ${
                            c.running ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"
                          }`}
                        />
                        <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                          {c.name}
                        </span>
                      </div>
                      <span
                        className={`u5-badge shrink-0 ${
                          c.running
                            ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                            : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        }`}
                      >
                        {c.state}
                      </span>
                    </div>
                    <div className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">{c.image}</div>
                    <div className="u5-mono truncate text-[11px] text-[var(--u5-ink-2)]">{c.status}</div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </>
      )}
    </section>
  );
}

function PVESection({ pve }: { pve: PVESnapshot }) {
  const pkgTempPct =
    pve.pkgTempC > 0 ? Math.max(4, Math.min(100, Math.round(((pve.pkgTempC - 25) / (95 - 25)) * 100))) : 0;

  return (
    <section className="u5-m-card flex flex-col gap-5 p-4 lg:!rounded-[var(--u5-r-panel)] lg:border lg:border-[var(--u5-hairline)] lg:bg-[var(--u5-surface)] lg:p-6 lg:!shadow-none">
      {/* Node Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
        <div className="flex min-w-0 items-center gap-3">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)] text-[var(--u5-ink)]">
            <Server size={20} />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {pve.name || "Proxmox VE"}
              </h2>
              <span
                className={`u5-badge ${
                  pve.online
                    ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                    : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                }`}
              >
                <span
                  className={`h-1.5 w-1.5 rounded-full ${pve.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`}
                />
                {pve.online ? tr("在线") : tr("离线")}
              </span>
              {pve.online && (
                <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                  {tr("VM 运行 {0}/{1}", pve.runningCount, pve.totalCount)}
                </span>
              )}
            </div>
            <div className="u5-mono mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{pve.cpuModel || "x86_64"} ({pve.cpuCores}C)</span>
              <span>·</span>
              <span>{pve.pveVersion || pve.kernel}</span>
              <span>·</span>
              <span>{pve.host}</span>
              {pve.uptimeSec > 0 && (
                <>
                  <span>·</span>
                  <span>{tr("运行 {0}", fmtUptimeZh(pve.uptimeSec))}</span>
                </>
              )}
            </div>
          </div>
        </div>

        <div className="u5-mono flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>Load {pve.load1.toFixed(2)} / {pve.load5.toFixed(2)}</span>
          {pve.nicName && (
            <span>
              {pve.nicName}{" "}
              <strong className="text-[var(--rate-down)]">↓{fmtMbps(pve.rxMbps)}</strong>{" "}
              <strong className="text-[var(--rate-up)]">↑{fmtMbps(pve.txMbps)}</strong>
            </span>
          )}
        </div>
      </div>

      {!pve.online ? (
        <div className="rounded-[var(--u5-r-panel)] bg-[var(--u5-bad-soft)] px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          {tr("无法通过 SSH 连接到 PVE ({0})：{1}", pve.host, pve.error || tr("连接超时"))}
        </div>
      ) : (
        <>
          {/* 4-column KPI strip */}
          <div className="grid grid-cols-2 gap-y-3 divide-x divide-[var(--u5-border)] py-1 text-center sm:grid-cols-4">
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("宿主机 CPU")}</div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {pve.cpuPct.toFixed(1)}%
              </div>
            </div>
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("CPU 封装功耗")}</div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {pve.pkgPowerW > 0 ? `${pve.pkgPowerW.toFixed(1)}W` : "—"}
              </div>
            </div>
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("封装温度")}</div>
              <div
                className={`u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold ${tempTone(pve.pkgTempC, 65, 80)}`}
              >
                {pve.pkgTempC > 0 ? `${Math.round(pve.pkgTempC)}°C` : "—"}
              </div>
            </div>
            <div className="px-2">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("物理内存")}</div>
              <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {pve.memUsedGb.toFixed(1)}
                <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">
                  /{pve.memTotalGb.toFixed(0)}G
                </span>
              </div>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-6 border-t border-[var(--u5-hairline)] pt-5 lg:grid-cols-12">
            {/* Left 5 cols: Thermal + PVE Storage + Host NVMe SMART */}
            <div className="flex flex-col gap-5 lg:col-span-5">
              {/* Thermal & Core Temps */}
              <div className="flex flex-col gap-2.5">
                <div className="flex items-center justify-between">
                  <span className="u5-sec-title">{tr("散热与传感器")}</span>
                  <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    coretemp · Intel RAPL
                  </span>
                </div>
                <div className="flex flex-col gap-2 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] p-3">
                  <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                    <span className="font-medium text-[var(--u5-ink-2)]">{tr("CPU 封装温度")}</span>
                    <span className={`u5-mono font-semibold ${tempTone(pve.pkgTempC, 65, 80)}`}>
                      {pve.pkgTempC > 0 ? `${pve.pkgTempC.toFixed(1)}°C` : "—"}
                    </span>
                  </div>
                  <div className="h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                    <div
                      className={`h-full rounded-full transition-all duration-300 ${
                        pve.pkgTempC >= 80
                          ? "bg-[var(--u5-bad)]"
                          : pve.pkgTempC >= 65
                            ? "bg-[var(--u5-warn)]"
                            : "bg-[var(--u5-ok)]"
                      }`}
                      style={{ width: `${pkgTempPct}%` }}
                    />
                  </div>
                  {(pve.coreTempsC.length > 0 || pve.extraTemps.length > 0) && (
                    <div className="u5-mono flex flex-wrap gap-1.5 pt-1 text-[11px]">
                      {pve.coreTempsC.map((t, i) => (
                        <span
                          key={`core-${i}`}
                          className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[var(--u5-ink-2)]"
                        >
                          C{i} {Math.round(t)}°
                        </span>
                      ))}
                      {pve.extraTemps.map((ex) => (
                        <span
                          key={ex.label}
                          className="rounded-[var(--u5-r-xs)] bg-[var(--u5-blue-soft)] px-1.5 py-0.5 text-[var(--u5-blue)]"
                        >
                          {ex.label} {Math.round(ex.tempC)}°
                        </span>
                      ))}
                    </div>
                  )}
                </div>
              </div>

              {/* PVE Storage Pools */}
              {pve.storages.length > 0 && (
                <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-4">
                  <span className="u5-sec-title">{tr("PVE 存储池")}</span>
                  {pve.storages.map((st) => (
                    <div key={st.name} className="flex flex-col gap-1">
                      <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
                        <div className="flex items-center gap-2">
                          <span className="u5-mono font-semibold text-[var(--u5-ink)]">{st.name}</span>
                          <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{st.type}</span>
                        </div>
                        <span className="u5-mono text-[var(--u5-ink-2)]">
                          {fmtStorageBytes(st.usedBytes)} / {fmtStorageBytes(st.totalBytes)} ({st.usePct.toFixed(0)}%)
                        </span>
                      </div>
                      <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                        <div
                          className={`h-full rounded-full ${pctBarTone(st.usePct, 80, 90)}`}
                          style={{ width: `${Math.max(2, Math.min(100, st.usePct))}%` }}
                        />
                      </div>
                    </div>
                  ))}
                </div>
              )}

              {/* PVE Host NVMe SMART */}
              {pve.disks.length > 0 && (
                <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-4">
                  <span className="u5-sec-title">{tr("宿主机系统盘 SMART")}</span>
                  <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] px-3.5 py-1">
                    {pve.disks.map((d) => (
                      <DiskRow key={d.name} disk={d} />
                    ))}
                  </div>
                </div>
              )}
            </div>

            {/* Right 7 cols: VMs & LXCs */}
            <div className="flex flex-col gap-3 lg:col-span-7">
              <div className="flex items-center justify-between">
                <span className="u5-sec-title">{tr("虚拟机与容器 (VM / LXC)")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("运行 {0} / {1}", pve.runningCount, pve.totalCount)}
                </span>
              </div>

              <div className="overflow-x-auto rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)]">
                <table className="w-full min-w-[540px] text-left text-[length:var(--u5-fs-sm)]">
                  <thead>
                    <tr className="border-b border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <th className="px-3 py-2 font-medium">{tr("实例")}</th>
                      <th className="px-3 py-2 font-medium">{tr("状态")}</th>
                      <th className="px-3 py-2 font-medium">{tr("CPU")}</th>
                      <th className="px-3 py-2 font-medium">{tr("内存")}</th>
                      <th className="px-3 py-2 font-medium">{tr("网络速率")}</th>
                      <th className="px-3 py-2 text-right font-medium">{tr("运行时长")}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--u5-hairline)]">
                    {pve.guests.map((g) => {
                      const running = g.status === "running";
                      return (
                        <tr
                          key={`${g.kind}-${g.vmid}`}
                          className={`transition hover:bg-[var(--u5-hover)] ${g.template ? "opacity-55" : ""}`}
                        >
                          <td className="px-3 py-2.5">
                            <div className="flex items-center gap-2">
                              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                {g.vmid}
                              </span>
                              <span className="font-semibold text-[var(--u5-ink)]">{g.name}</span>
                              {g.template && (
                                <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                                  {tr("模板")}
                                </span>
                              )}
                              {!g.template && g.tags && (
                                <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                                  {g.tags}
                                </span>
                              )}
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <span
                              className={`u5-badge ${
                                running
                                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                              }`}
                            >
                              {running ? tr("运行中") : tr("已停止")}
                            </span>
                          </td>
                          <td className="u5-mono px-3 py-2.5 text-[var(--u5-ink-2)]">
                            {running ? `${g.cpuPct.toFixed(1)}%` : "—"}
                            <span className="ml-1 text-[11px] text-[var(--u5-ink-3)]">/{g.cpus}C</span>
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex flex-col gap-1">
                              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                                {running ? `${g.memUsedGb.toFixed(1)} / ${g.memMaxGb.toFixed(0)}G` : `${g.memMaxGb.toFixed(0)}G`}
                              </span>
                              {running && (
                                <div className="h-1 w-20 overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                                  <div
                                    className={`h-full rounded-full ${pctBarTone(g.memPct, 85, 95)}`}
                                    style={{ width: `${Math.max(3, Math.min(100, g.memPct))}%` }}
                                  />
                                </div>
                              )}
                            </div>
                          </td>
                          <td className="u5-mono px-3 py-2.5 text-[length:var(--u5-fs-xs)]">
                            {running ? (
                              <span className="inline-flex items-center gap-1.5">
                                <span className="text-[var(--rate-down)]">↓{fmtMbps(g.netInMbps)}</span>
                                <span className="text-[var(--rate-up)]">↑{fmtMbps(g.netOutMbps)}</span>
                              </span>
                            ) : (
                              <span className="text-[var(--u5-ink-3)]">—</span>
                            )}
                          </td>
                          <td className="u5-mono px-3 py-2.5 text-right text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                            {running && g.uptimeSec > 0 ? fmtUptimeZh(g.uptimeSec) : "—"}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </>
      )}
    </section>
  );
}

export function HardwareInfraSection() {
  const [data, setData] = useState<InfraOverviewResp | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [scope, setScope] = useState<NodeScope>("all");

  useEffect(() => {
    let ctl: AbortController | undefined;
    const stop = pollVisible(
      async () => {
        ctl = new AbortController();
        const next = await fetchInfraOverview(ctl.signal);
        if (!ctl.signal.aborted) {
          if (next) setData(next);
          setLoading(false);
        }
      },
      () => ctl?.abort(),
      10000,
      true,
    );
    return stop;
  }, []);

  const handleRefresh = useCallback(async () => {
    setRefreshing(true);
    try {
      const next = await refreshInfraOverview();
      if (next) setData(next);
    } finally {
      setRefreshing(false);
    }
  }, []);

  if (loading && !data) {
    return (
      <div className="flex flex-col gap-4">
        <div className="h-44 animate-pulse rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)]" />
        <div className="h-44 animate-pulse rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)]" />
      </div>
    );
  }

  const nasEnabled = Boolean(data?.nas?.enabled);
  const pveEnabled = Boolean(data?.pve?.enabled);

  if (!nasEnabled && !pveEnabled) {
    return (
      <section className="u5-m-card flex flex-col items-center gap-3 p-8 text-center lg:border lg:border-[var(--u5-hairline)] lg:bg-[var(--u5-surface)]">
        <Server size={28} className="text-[var(--u5-ink-3)]" />
        <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
          {tr("尚未配置 NAS 或 PVE 节点")}
        </div>
        <p className="max-w-md text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("通过环境变量 NAS_SSH_HOST / PVE_SSH_HOST 指定内网地址并配置 SSH 免密登录后，即可在此统一监控存储池、机械硬盘 SMART、Docker 容器与宿主机虚拟机。")}
        </p>
      </section>
    );
  }

  const updatedLabel = data?.updatedAt
    ? new Date(data.updatedAt).toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit" })
    : "—";

  return (
    <div className="flex flex-col gap-5">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        {nasEnabled && pveEnabled ? (
          <CapsuleSeg
            value={scope}
            onChange={setScope}
            options={[
              { id: "all", label: tr("全部节点 (2)") },
              { id: "nas", label: data?.nas.name || "NAS" },
              { id: "pve", label: data?.pve.name || "PVE" },
            ]}
          />
        ) : (
          <span className="u5-sec-title">{nasEnabled ? data?.nas.name || "NAS" : data?.pve.name || "PVE"}</span>
        )}

        <div className="flex items-center gap-3">
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("更新于 {0}", updatedLabel)}
          </span>
          <button
            type="button"
            onClick={() => void handleRefresh()}
            disabled={refreshing}
            className="inline-flex h-8 items-center gap-1.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)] transition hover:bg-[var(--u5-hover)] disabled:opacity-50"
          >
            <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
            <span>{refreshing ? tr("采集中…") : tr("刷新 SMART 与状态")}</span>
          </button>
        </div>
      </div>

      {nasEnabled && (scope === "all" || scope === "nas") && data?.nas && <NASSection nas={data.nas} />}
      {pveEnabled && (scope === "all" || scope === "pve") && data?.pve && <PVESection pve={data.pve} />}
    </div>
  );
}
