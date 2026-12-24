import { tr } from "../../i18n/index.ts";
import { useMemo, useState } from "react";
import { IconSearch as Search } from "./KubaiIcons";
import type { NetworkSnapshot } from "../../types/network";
import type { ThemePreference } from "../../utils/theme";
import { createLiveBaseSnapshot } from "../../engine/liveAdapter";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { MobileGlassHeader } from "./UniFiPrimitives";
import {
  MOBILE_SETTING_GROUPS,
  SETTINGS_NAV,
  fmtKernel,
  type SettingKey,
} from "../../features/settings/SettingsNavConfig";
import { SettingsMobileIndex } from "../../features/settings/SettingsMobileIndex";
import { SettingsSectionBody } from "../../features/settings/SettingsSectionBody";

const BASE_SNAP: NetworkSnapshot = createLiveBaseSnapshot();

const selectSettingsSlice = (s: TelemetryState) => ({
  router: s.snap.router,
  mihomo: s.snap.mihomo,
  wanOnline: s.snap.wanOnline,
  dns: s.snap.dns,
  storage: s.snap.storage,
  tailscale: s.snap.tailscale,
  plugins: s.snap.plugins,
  clients: s.snap.clients,
});

interface SettingsV5Props {
  section: SettingKey | "main";
  onSelectSection: (section: SettingKey) => void;
  onCloseSection: () => void;
  snap?: NetworkSnapshot;
  live: boolean;
  themePref: ThemePreference;
  onChangeThemePref: (pref: ThemePreference) => void;
}

export function SettingsV5({
  section,
  onSelectSection,
  onCloseSection,
  snap: snapProp,
  live,
  themePref,
  onChangeThemePref,
}: SettingsV5Props) {
  const storeSlice = useTelemetrySlice(selectSettingsSlice, shallowEqual);
  const snap = useMemo<NetworkSnapshot>(
    () =>
      snapProp ?? {
        ...BASE_SNAP,
        ...storeSlice,
      },
    [snapProp, storeSlice],
  );
  const compact = useCompactLayout();
  const active: SettingKey = section === "main" ? "surge" : section;
  const mobileDrill = section !== "main";
  const [query, setQuery] = useState("");

  const filteredNav = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return SETTINGS_NAV;
    return SETTINGS_NAV.filter((item) => item.label.toLowerCase().includes(q) || item.id.includes(q));
  }, [query]);

  const activeNavItem = SETTINGS_NAV.find((n) => n.id === active);

  if (compact) {
    if (!mobileDrill) {
      return <SettingsMobileIndex title={tr("设置")} groups={MOBILE_SETTING_GROUPS} onOpenSetting={onSelectSection} />;
    }
    return (
      <div className="flex flex-1 flex-col gap-4 bg-[var(--u5-m-bg)] px-4 pt-2 pb-8 md:hidden">
        <MobileGlassHeader
          title={activeNavItem?.label ?? tr("设置")}
          onBack={onCloseSection}
          backLabel={tr("设置")}
        />
        <SettingsSectionBody
          active={active}
          snap={snap}
          live={live}
          compact
          themePref={themePref}
          onChangeThemePref={onChangeThemePref}
        />
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden">
      <aside className="flex w-[268px] shrink-0 flex-col border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)] lg:w-[288px]">
        <div className="flex flex-col gap-2.5 border-b border-[var(--u5-hairline)] p-4">
          <div className="u5-search">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("搜索设置项")}
              aria-label={tr("搜索设置项")}
            />
          </div>
          <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{snap.mihomo.version || "Surge Mac"}</span>
            <span>{fmtKernel(snap.router.kernelVersion)}</span>
          </div>
        </div>

        <nav className="flex-1 overflow-y-auto p-2.5" aria-label={tr("系统设置导航")}>
          <div className="flex flex-col gap-0.5">
            {filteredNav.map((item) => {
              const Icon = item.icon;
              const isSelected = active === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => onSelectSection(item.id)}
                  className={`flex w-full items-center gap-2.5 rounded-[var(--u5-r-sm)] px-3 py-2.5 text-left text-[length:var(--u5-fs-sm)] font-medium transition ${
                    isSelected
                      ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                      : "text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
                  }`}
                >
                  <Icon size={15} />
                  <span className="truncate">{item.label}</span>
                </button>
              );
            })}
          </div>
        </nav>
      </aside>

      <main className="u5-pane-scroll flex min-w-0 flex-1 flex-col gap-5 bg-[var(--u5-canvas)] px-6 py-6 lg:px-8">
        <div className="flex items-center justify-between border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex flex-col gap-0.5">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {activeNavItem?.label ?? tr("设置")}
            </h1>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {snap.router.model || "Apple Mac mini (M4)"} · {snap.router.osVersion || "macOS"}
            </span>
          </div>
        </div>

        <SettingsSectionBody
          active={active}
          snap={snap}
          live={live}
          compact={false}
          themePref={themePref}
          onChangeThemePref={onChangeThemePref}
        />
      </main>
    </div>
  );
}
