import { tr } from "../../i18n/index.ts";
import type React from "react";
import {
  IconKey as KeyRound,
  IconNetwork as Network,
  IconServer as Server,
  IconSliders as Sliders,
  IconZap as Zap,
} from "../../components/v5/KubaiIcons";

export type SettingKey = "surge" | "lan" | "dns" | "vpn" | "system";

export interface SettingsNavItem {
  id: SettingKey;
  label: string;
  icon: React.ComponentType<{ size?: number }>;
}

export const SETTINGS_NAV: SettingsNavItem[] = [
  { id: "surge", label: tr("Surge 网关与开关"), icon: Zap },
  { id: "lan", label: tr("局域网与 DHCP"), icon: Network },
  { id: "dns", label: tr("自定义 DNS"), icon: Sliders },
  { id: "vpn", label: "Tailscale", icon: KeyRound },
  { id: "system", label: tr("系统与运维"), icon: Server },
];

export const MOBILE_SETTING_GROUPS: Array<{ label: string; ids: SettingKey[] }> = [
  { label: tr("网关与网络"), ids: ["surge", "lan", "dns", "vpn"] },
  { label: tr("系统与运维"), ids: ["system"] },
];

export function fmtKernel(v?: string): string {
  const s = String(v ?? "").trim();
  return s || "Darwin";
}
