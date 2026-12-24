import { DomainBrandIcon } from "./DomainBrandIcon";

const DOMAIN_FOR_APP: Record<string, string> = {
  youtube: "youtube.com",
  openai: "openai.com",
  claude: "anthropic.com",
  github: "github.com",
  google: "google.com",
  telegram: "telegram.org",
  apple: "apple.com",
  microsoft: "microsoft.com",
  cloudflare: "cloudflare.com",
  x: "x.com",
  spotify: "spotify.com",
  netflix: "netflix.com",
  bilibili: "bilibili.com",
  xiaomi: "xiaomi.com",
  steam: "steampowered.com",
  homelab: "home.local",
};

const APP_BADGE: Record<string, { bg: string; fg: string; text: string }> = {
  wechat: { bg: "#07C160", fg: "#FFFFFF", text: "微" },
  douyin: { bg: "#111827", fg: "#FFFFFF", text: "抖" },
  xiaohongshu: { bg: "#FF2442", fg: "#FFFFFF", text: "红" },
  feishu: { bg: "#3370FF", fg: "#FFFFFF", text: "飞" },
  qq: { bg: "#12B7F5", fg: "#FFFFFF", text: "Q" },
  bytedance: { bg: "#3C8CFF", fg: "#FFFFFF", text: "字" },
  taobao: { bg: "#FF5000", fg: "#FFFFFF", text: "淘" },
  jd: { bg: "#E1251B", fg: "#FFFFFF", text: "京" },
  pdd: { bg: "#E02E24", fg: "#FFFFFF", text: "拼" },
  weibo: { bg: "#E6162D", fg: "#FFFFFF", text: "博" },
  zhihu: { bg: "#0066FF", fg: "#FFFFFF", text: "知" },
};

/** Renders recognizable brand icons for concrete apps (WeChat, Douyin, Bilibili, Xiaohongshu, etc.). */
export function AppBrandIcon({ id, label, size = 16 }: { id: string; label?: string; size?: number }) {
  const key = id.toLowerCase();

  // Reuse crisp built-in brand SVGs where available
  if (DOMAIN_FOR_APP[key]) {
    return <DomainBrandIcon host={DOMAIN_FOR_APP[key]} size={size} />;
  }

  // Dedicated vector icon for WeChat (iconic double speech bubbles)
  if (key === "wechat") {
    return (
      <svg viewBox="0 0 20 20" width={size} height={size} className="shrink-0" aria-hidden="true">
        <rect x="1" y="1" width="18" height="18" rx="4.5" fill="#07C160" />
        <ellipse cx="8.2" cy="8.8" rx="4.4" ry="3.6" fill="#FFFFFF" />
        <circle cx="6.7" cy="8.3" r="0.65" fill="#07C160" />
        <circle cx="9.6" cy="8.3" r="0.65" fill="#07C160" />
        <ellipse cx="12.5" cy="11.8" rx="3.7" ry="3.0" fill="#E8FFF1" />
        <circle cx="11.3" cy="11.5" r="0.55" fill="#07C160" />
        <circle cx="13.7" cy="11.5" r="0.55" fill="#07C160" />
      </svg>
    );
  }

  // Dedicated vector icon for Douyin (iconic cyan/rose musical note)
  if (key === "douyin") {
    return (
      <svg viewBox="0 0 20 20" width={size} height={size} className="shrink-0" aria-hidden="true">
        <rect x="1" y="1" width="18" height="18" rx="4.5" fill="#111827" />
        <path d="M11.6 4.8v6.7a2.5 2.5 0 1 1-1.9-2.4v1.7a1 1 0 1 0 .6.9V4.8h1.8c.2 1.2 1.1 2.1 2.3 2.3v1.6a4 4 0 0 1-2.8-1.1" fill="none" stroke="#25F4EE" strokeWidth="1.35" strokeLinecap="round" strokeLinejoin="round" transform="translate(-0.5,-0.3)" />
        <path d="M11.6 4.8v6.7a2.5 2.5 0 1 1-1.9-2.4v1.7a1 1 0 1 0 .6.9V4.8h1.8c.2 1.2 1.1 2.1 2.3 2.3v1.6a4 4 0 0 1-2.8-1.1" fill="none" stroke="#FE2C55" strokeWidth="1.35" strokeLinecap="round" strokeLinejoin="round" transform="translate(0.5,0.3)" />
        <path d="M11.6 4.8v6.7a2.5 2.5 0 1 1-1.9-2.4v1.7a1 1 0 1 0 .6.9V4.8h1.8c.2 1.2 1.1 2.1 2.3 2.3v1.6a4 4 0 0 1-2.8-1.1" fill="none" stroke="#FFFFFF" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    );
  }

  // Clean colored monogram badge for Xiaohongshu, Feishu, Taobao, JD, PDD, Weibo, Zhihu, QQ, ByteDance
  const badge = APP_BADGE[key];
  if (badge) {
    return (
      <svg viewBox="0 0 20 20" width={size} height={size} className="shrink-0" aria-hidden="true">
        <rect x="1" y="1" width="18" height="18" rx="4.5" fill={badge.bg} />
        <text
          x="10"
          y="13.6"
          textAnchor="middle"
          fill={badge.fg}
          fontSize="10.2"
          fontWeight="700"
          fontFamily="-apple-system, BlinkMacSystemFont, PingFang SC, sans-serif"
        >
          {badge.text}
        </text>
      </svg>
    );
  }

  // Neutral fallback glyph
  const ch = (label || id || "?").trim().slice(0, 1).toUpperCase();
  return (
    <svg viewBox="0 0 20 20" width={size} height={size} className="shrink-0" aria-hidden="true">
      <rect x="1" y="1" width="18" height="18" rx="4.5" fill="var(--u5-subtle)" stroke="var(--u5-hairline)" strokeWidth="1" />
      <text
        x="10"
        y="13.5"
        textAnchor="middle"
        fill="var(--u5-ink-2)"
        fontSize="9.5"
        fontWeight="600"
        fontFamily="-apple-system, BlinkMacSystemFont, sans-serif"
      >
        {ch}
      </text>
    </svg>
  );
}
