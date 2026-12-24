import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import type { NetworkSnapshot } from "../../types/network";
import type { ThemePreference } from "../../utils/theme";
import { AuditLogPanel } from "../../components/tools/AuditLogPanel";
import { DhcpLedgerPanel } from "../../components/gateway/DhcpLedgerPanel";
import { DnsObservePanel } from "../../components/observe/DnsObservePanel";
import { httpGet, httpPost } from "../../lib/http";
import { fmtBytes } from "../../lib/format";
import { CapsuleSeg, OutlineSeg, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";
import { LanguageSetting } from "./LanguageSetting";
import { fmtKernel, type SettingKey } from "./SettingsNavConfig";

interface SurgeSettingsSnapshot {
  ok: boolean;
  version: string;
  mode: string;
  features: Record<string, boolean>;
  modules: {
    enabled?: string[];
    available?: string[];
  };
  dataDir: string;
  persistedFiles: Array<{
    name: string;
    bytes: number;
    updatedAt: number;
  }>;
  publicAuth: {
    enabled: boolean;
    passwordConfigured: boolean;
  };
}

const SURGE_FEATURE_META: Array<{ key: string; label: string; desc: string }> = [
  { key: "enhanced_mode", label: tr("增强模式 (VIF)"), desc: tr("虚拟网卡透明接管局域网和本机流量") },
  { key: "mitm", label: tr("MITM 解密"), desc: tr("对配置主机名的 HTTPS 流量执行解密重写") },
  { key: "rewrite", label: tr("URL 重写 (Rewrite)"), desc: tr("启用请求重定向、Header 修改与广告拦截") },
  { key: "scripting", label: tr("脚本引擎 (Scripting)"), desc: tr("运行配置与模块中的 JavaScript 脚本") },
  { key: "capture", label: tr("HTTP 抓包"), desc: tr("记录完整请求体与响应体用于调试") },
  { key: "system_proxy", label: tr("系统代理"), desc: tr("设置 macOS 全局 HTTP/SOCKS 系统代理") },
];

interface SettingsSectionBodyProps {
  active: SettingKey;
  snap: NetworkSnapshot;
  live: boolean;
  compact: boolean;
  themePref: ThemePreference;
  onChangeThemePref: (pref: ThemePreference) => void;
}

export function SettingsSectionBody({
  active,
  snap,
  live,
  compact,
  themePref,
  onChangeThemePref,
}: SettingsSectionBodyProps) {
  const [surgeSettings, setSurgeSettings] = useState<SurgeSettingsSnapshot | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ tone: "ok" | "err"; text: string } | null>(null);

  const loadSurgeSettings = useCallback(async () => {
    try {
      const res = await httpGet<SurgeSettingsSnapshot>("/api/v1/surge/settings", { cache: "no-store" });
      if (res && res.ok) setSurgeSettings(res);
    } catch {
      // ignore transient errors
    }
  }, []);

  useEffect(() => {
    if (active === "surge" || active === "system") {
      void loadSurgeSettings();
    }
  }, [active, loadSurgeSettings]);

  useEffect(() => {
    if (!msg) return;
    const t = window.setTimeout(() => setMsg(null), 4000);
    return () => window.clearTimeout(t);
  }, [msg]);

  const toggleFeature = async (key: string, nextVal: boolean) => {
    if (busyKey) return;
    setBusyKey(`feat:${key}`);
    setMsg(null);
    try {
      const res = await httpPost<{ ok: boolean; error?: string }>("/api/v1/surge/feature", {
        name: key,
        enabled: nextVal,
      });
      if (res?.ok) {
        setSurgeSettings((prev) =>
          prev ? { ...prev, features: { ...prev.features, [key]: nextVal } } : prev,
        );
        setMsg({ tone: "ok", text: tr("已更新 Surge 功能状态") });
      } else {
        setMsg({ tone: "err", text: res?.error || tr("更新失败") });
      }
    } catch (e) {
      setMsg({ tone: "err", text: e instanceof Error ? e.message : tr("请求失败") });
    } finally {
      setBusyKey(null);
    }
  };

  const runAction = async (id: string, url: string, okText: string) => {
    if (busyKey) return;
    setBusyKey(id);
    setMsg(null);
    try {
      const res = await httpPost<{ ok: boolean; error?: string }>(url, {});
      if (res?.ok) {
        setMsg({ tone: "ok", text: okText });
        await loadSurgeSettings();
      } else {
        setMsg({ tone: "err", text: res?.error || tr("操作失败") });
      }
    } catch (e) {
      setMsg({ tone: "err", text: e instanceof Error ? e.message : tr("网络异常") });
    } finally {
      setBusyKey(null);
    }
  };

  if (active === "surge") {
    const enabledModules = surgeSettings?.modules?.enabled ?? [];
    return (
      <div className="flex max-w-[840px] flex-col gap-5">
        <section className="u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <span className="u5-sec-title">{tr("Surge 网关核心开关")}</span>
              <span className="u5-badge u5-mono bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                {surgeSettings?.version || snap.mihomo.version || "Surge Mac"}
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={busyKey !== null}
                onClick={() => void runAction("flush-dns", "/api/v1/surge/flush-dns", tr("已清空 Surge DNS 缓存"))}
                className="u5-btn u5-btn-secondary"
              >
                {busyKey === "flush-dns" ? tr("清空中...") : tr("清空 DNS 缓存")}
              </button>
              <button
                type="button"
                disabled={busyKey !== null}
                onClick={() =>
                  void runAction("update-res", "/api/v1/mihomo/rules/update", tr("已触发外部规则与资源更新"))
                }
                className="u5-btn u5-btn-secondary"
              >
                <RefreshCw size={13} className={busyKey === "update-res" ? "animate-spin text-[var(--u5-blue)]" : ""} />
                <span>{tr("更新外部资源")}</span>
              </button>
              <button
                type="button"
                disabled={busyKey !== null}
                onClick={() => void runAction("reload", "/api/v1/surge/reload", tr("已重新加载 Surge 配置"))}
                className="u5-btn u5-btn-primary"
              >
                {busyKey === "reload" ? tr("重载中...") : tr("重载配置")}
              </button>
            </div>
          </div>

          {msg && (
            <div
              className={`rounded-[var(--u5-r-sm)] px-3 py-2 text-[length:var(--u5-fs-sm)] ${
                msg.tone === "ok"
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
              }`}
            >
              {msg.text}
            </div>
          )}

          <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
            {SURGE_FEATURE_META.map((feat) => {
              const enabled = Boolean(surgeSettings?.features?.[feat.key]);
              const isBusy = busyKey === `feat:${feat.key}`;
              return (
                <div key={feat.key} className="flex items-center justify-between gap-4 px-4 py-3">
                  <div className="min-w-0 flex-1">
                    <div className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{feat.label}</div>
                    <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{feat.desc}</div>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={enabled}
                    disabled={busyKey !== null || !surgeSettings}
                    onClick={() => void toggleFeature(feat.key, !enabled)}
                    className={`relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition-colors ${
                      enabled ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-border)]"
                    } ${isBusy ? "opacity-60" : ""}`}
                  >
                    <span
                      className={`inline-block h-5 w-5 transform rounded-full bg-white shadow transition-transform ${
                        enabled ? "translate-x-[22px]" : "translate-x-0.5"
                      }`}
                    />
                  </button>
                </div>
              );
            })}
          </div>
        </section>

        <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
          <div className="flex items-center justify-between">
            <span className="u5-sec-title">{tr("已启用 Surge 模块")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("{0} 个模块", enabledModules.length)}
            </span>
          </div>
          {enabledModules.length > 0 ? (
            <div className="flex flex-wrap gap-2">
              {enabledModules.map((m) => (
                <span
                  key={m}
                  className="u5-badge border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
                >
                  {m}
                </span>
              ))}
            </div>
          ) : (
            <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("当前未启用额外模块")}</div>
          )}
        </section>
      </div>
    );
  }

  if (active === "lan") {
    return (
      <div className="flex max-w-[840px] flex-col gap-5">
        <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
          <span className="u5-sec-title">{tr("Mac mini Surge 网关网络")}</span>
          <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
            {[
              [tr("本机局域网 IP"), snap.router.gatewayIp || "—"],
              [tr("公网出口 IP"), snap.router.wanIp || "—"],
              [tr("宽带运营商"), snap.router.ispDisplay || snap.router.ispName || "—"],
              [tr("DHCP 托管引擎"), "Surge Mac DHCP"],
            ].map(([label, value]) => (
              <div key={label} className="flex items-center justify-between gap-3 border-b border-[var(--u5-hairline)] py-2">
                <dt className="text-[var(--u5-ink-3)]">{label}</dt>
                <dd className="u5-mono font-medium text-[var(--u5-ink)]">{value}</dd>
              </div>
            ))}
          </dl>
        </section>
        <section className="u5-m-card flex flex-col p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
          <DhcpLedgerPanel />
        </section>
      </div>
    );
  }

  if (active === "dns") {
    return (
      <div className="flex max-w-[840px] flex-col gap-5">
        <DnsObservePanel snap={snap} live={live} />
      </div>
    );
  }

  if (active === "vpn") {
    return (
      <div className="flex max-w-[840px] flex-col gap-5">
        <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
          <div className="flex items-center justify-between gap-2">
            <span className="u5-sec-title">{tr("Surge 内置 Tailscale 组网")}</span>
            <span
              className={`u5-badge ${
                snap.tailscale.online
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
              }`}
            >
              {snap.tailscale.online ? tr("运行中") : tr("未连接")}
            </span>
          </div>
          <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
            {[
              [tr("节点地址 / 域名"), snap.tailscale.subnet || "—"],
              [tr("协议版本"), snap.tailscale.version || "—"],
              [tr("在线对端节点"), typeof snap.tailscale.peersOnline === "number" ? `${snap.tailscale.peersOnline} 台` : "—"],
              [
                tr("直连 / 中继"),
                typeof snap.tailscale.directPeers === "number"
                  ? `${snap.tailscale.directPeers} 直连 / ${snap.tailscale.relayPeers ?? 0} 中继`
                  : "—",
              ],
            ].map(([label, value]) => (
              <div key={label} className="flex items-center justify-between gap-3 border-b border-[var(--u5-hairline)] py-2">
                <dt className="text-[var(--u5-ink-3)]">{label}</dt>
                <dd className="u5-mono font-medium text-[var(--u5-ink)]">{value}</dd>
              </div>
            ))}
          </dl>
        </section>
      </div>
    );
  }

  // active === "system"
  const persistedFiles = surgeSettings?.persistedFiles ?? [];
  const totalPersistedBytes = persistedFiles.reduce((sum, f) => sum + f.bytes, 0);

  return (
    <div className="flex max-w-[840px] flex-col gap-5">
      {/* Appearance & Language */}
      <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <span className="u5-sec-title">{tr("界面外观与语言")}</span>
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--u5-hairline)] pb-3">
          <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("主题外观")}</span>
          {compact ? (
            <div className="w-[210px]">
              <OutlineSeg<ThemePreference>
                ariaLabel={tr("主题外观")}
                value={themePref}
                onChange={onChangeThemePref}
                options={[
                  { id: "system", label: tr("跟随系统") },
                  { id: "light", label: tr("浅色") },
                  { id: "dark", label: tr("深色") },
                ]}
              />
            </div>
          ) : (
            <CapsuleSeg<ThemePreference>
              value={themePref}
              onChange={onChangeThemePref}
              options={[
                { id: "system", label: tr("跟随系统") },
                { id: "light", label: tr("浅色") },
                { id: "dark", label: tr("深色") },
              ]}
            />
          )}
        </div>
        <LanguageSetting compact={compact} />
      </section>

      {/* Host & Auth & Local Persistence */}
      <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <span className="u5-sec-title">{tr("宿主机与访问安全")}</span>
        <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-[length:var(--u5-fs-sm)] sm:grid-cols-2">
          {[
            [tr("主机型号"), snap.router.model || "Apple Mac mini (M4)"],
            [tr("系统版本"), snap.router.osVersion || "macOS"],
            [tr("内核版本"), fmtKernel(snap.router.kernelVersion)],
            [tr("连续运行"), fmtUptimeZh(snap.router.uptimeSec)],
            [tr("数据源模式"), live ? tr("实时连接 (Surge + AX86U)") : tr("离线")],
            [
              tr("公网访问鉴权"),
              surgeSettings?.publicAuth?.enabled
                ? surgeSettings.publicAuth.passwordConfigured
                  ? tr("已启用（内网免密 / 公网密码已配置）")
                  : tr("已启用（公网默认拒绝，尚未设密码）")
                : tr("已关闭"),
            ],
          ].map(([label, value]) => (
            <div key={label} className="flex items-center justify-between gap-3 border-b border-[var(--u5-hairline)] py-2">
              <dt className="shrink-0 text-[var(--u5-ink-3)]">{label}</dt>
              <dd className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">{value}</dd>
            </div>
          ))}
        </dl>
      </section>

      {/* Local persistence status */}
      <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="u5-sec-title">{tr("本地持久化状态")}</span>
            <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
              {fmtBytes(totalPersistedBytes)}
            </span>
          </div>
          <button
            type="button"
            disabled={busyKey !== null}
            onClick={() => void runAction("flush-state", "/api/v1/surge/flush-state", tr("已立即将内存状态刷盘到本地"))}
            className="u5-btn u5-btn-secondary"
          >
            {busyKey === "flush-state" ? tr("存盘中...") : tr("立即落盘")}
          </button>
        </div>

        {msg && (
          <div
            className={`rounded-[var(--u5-r-sm)] px-3 py-2 text-[length:var(--u5-fs-sm)] ${
              msg.tone === "ok"
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
            }`}
          >
            {msg.text}
          </div>
        )}

        <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("每 10 分钟及优雅退出自动原子写盘 · 路径：{0}", surgeSettings?.dataDir || "~/.local/share/homelab-surge")}
        </div>

        {persistedFiles.length > 0 && (
          <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
            {persistedFiles.map((f) => (
              <div key={f.name} className="u5-mono flex items-center justify-between gap-3 px-3.5 py-2 text-[length:var(--u5-fs-xs)]">
                <span className="font-medium text-[var(--u5-ink)]">{f.name}</span>
                <span className="text-[var(--u5-ink-3)]">{fmtBytes(f.bytes)}</span>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Running gateway services */}
      {snap.plugins.length > 0 && (
        <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
          <span className="u5-sec-title">{tr("运行中的网关组件")}</span>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {snap.plugins.map((svc) => (
              <div
                key={svc.id}
                className="flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2 text-[length:var(--u5-fs-sm)]"
              >
                <span className="truncate font-medium text-[var(--u5-ink)]">{svc.name}</span>
                <span
                  className={`u5-badge shrink-0 ${
                    svc.status === "running"
                      ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  }`}
                >
                  {svc.status === "running" ? tr("运行中") : tr("已停止")}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Audit log */}
      <section className="u5-m-card flex flex-col p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <AuditLogPanel />
      </section>
    </div>
  );
}
