import { tr } from "../i18n/index.ts";

// Concrete application identities (mirrors surge-agent/app_tracker.go)
const categories = {
  wechat: { id: "wechat", label: tr("微信"), iconId: "wechat" },
  douyin: { id: "douyin", label: tr("抖音"), iconId: "douyin" },
  bilibili: { id: "bilibili", label: "Bilibili", iconId: "bilibili" },
  xiaohongshu: { id: "xiaohongshu", label: tr("小红书"), iconId: "xiaohongshu" },
  youtube: { id: "youtube", label: "YouTube", iconId: "youtube" },
  feishu: { id: "feishu", label: tr("飞书"), iconId: "feishu" },
  qq: { id: "qq", label: tr("QQ / 腾讯"), iconId: "qq" },
  bytedance: { id: "bytedance", label: tr("字节 / 豆包"), iconId: "bytedance" },
  apple: { id: "apple", label: "Apple / iCloud", iconId: "apple" },
  openai: { id: "openai", label: "OpenAI", iconId: "openai" },
  claude: { id: "claude", label: "Claude", iconId: "claude" },
  google: { id: "google", label: "Google / Gemini", iconId: "google" },
  github: { id: "github", label: "GitHub", iconId: "github" },
  telegram: { id: "telegram", label: "Telegram", iconId: "telegram" },
  x: { id: "x", label: "X / Twitter", iconId: "x" },
  netflix: { id: "netflix", label: "Netflix", iconId: "netflix" },
  spotify: { id: "spotify", label: "Spotify", iconId: "spotify" },
  taobao: { id: "taobao", label: tr("淘宝 / 阿里"), iconId: "taobao" },
  jd: { id: "jd", label: tr("京东"), iconId: "jd" },
  pdd: { id: "pdd", label: tr("拼多多"), iconId: "pdd" },
  weibo: { id: "weibo", label: tr("微博"), iconId: "weibo" },
  zhihu: { id: "zhihu", label: tr("知乎"), iconId: "zhihu" },
  xiaomi: { id: "xiaomi", label: tr("小米 / 米家"), iconId: "xiaomi" },
  microsoft: { id: "microsoft", label: "Microsoft", iconId: "microsoft" },
  steam: { id: "steam", label: tr("Steam / 游戏"), iconId: "steam" },
  cloudflare: { id: "cloudflare", label: "Cloudflare", iconId: "cloudflare" },
  homelab: { id: "homelab", label: tr("自建 / 内网"), iconId: "homelab" },
  other: { id: "other", label: tr("其他应用"), iconId: "other" },
} as const;

export function appCategoryById(id: string) {
  return Object.hasOwn(categories, id) ? categories[id as keyof typeof categories] : categories.other;
}

const suffixes = new Map<string, keyof typeof categories>();
const domains: Partial<Record<keyof typeof categories, string[]>> = {
  wechat: [
    "weixin.qq.com", "wechat.com", "servicewechat.com", "wx.qq.com", "wx2.qq.com",
    "weixinbridge.com", "tenpay.com", "wx.qlogo.cn", "mmbiz.qpic.cn", "res.wx.qq.com",
    "mp.weixin.qq.com", "weixin110.qq.com",
  ],
  douyin: [
    "douyin.com", "douyinvod.com", "douyinpic.com", "douyincdn.com", "douyinliving.com",
    "iesdouyin.com", "amemv.com", "zjcdn.com", "bytevcloudapi.com",
    "tiktok.com", "tiktokv.com", "tiktokcdn.com",
  ],
  bilibili: [
    "bilibili.com", "bilivideo.com", "bilivideo.cn", "hdslb.com",
    "biliapi.net", "biliapi.com", "acgvideo.com", "biligame.com", "b23.tv",
  ],
  xiaohongshu: ["xiaohongshu.com", "xhscdn.com", "xhscdn.net", "fengkongcloud.com"],
  youtube: ["youtube.com", "googlevideo.com", "ytimg.com", "youtu.be", "ggpht.com"],
  feishu: ["feishu.cn", "feishucdn.com", "larksuite.com", "larkoffice.com", "larkcdn.com", "bytetos.com"],
  qq: [
    "qq.com", "qpic.cn", "qlogo.cn", "gtimg.cn", "gtimg.com",
    "tencent.com", "myqcloud.com", "tencent-cloud.net", "qcloud.com", "v.qq.com", "weiyun.com",
  ],
  bytedance: [
    "bytedance.com", "byteimg.com", "bytedns.com", "snssdk.com", "pstatp.com",
    "toutiao.com", "ixigua.com", "doubao.com", "zijieapi.com", "volces.com", "bytegoofy.com",
  ],
  apple: [
    "apple.com", "icloud.com", "icloud-content.com", "mzstatic.com",
    "cdn-apple.com", "aaplimg.com", "apple-dns.net", "apple-cloudkit.com",
    "apple.news", "me.com", "mac.com",
  ],
  openai: ["openai.com", "chatgpt.com", "oaiusercontent.com", "oaistatic.com", "sora.com"],
  claude: ["anthropic.com", "claude.ai", "claude.com"],
  google: [
    "google.com", "googleapis.com", "gstatic.com", "googleusercontent.com",
    "gvt1.com", "gvt2.com", "1e100.net", "android.com", "firebaseio.com", "withgoogle.com", "g.co", "deepmind.com",
  ],
  github: ["github.com", "githubusercontent.com", "githubassets.com", "githubcopilot.com", "ghcr.io", "github.io"],
  telegram: ["telegram.org", "t.me", "tdesktop.com", "telegra.ph"],
  x: ["x.com", "twitter.com", "twimg.com", "t.co"],
  netflix: ["netflix.com", "nflxvideo.net", "nflxso.net", "nflximg.net"],
  spotify: ["spotify.com", "scdn.co"],
  taobao: [
    "taobao.com", "tmall.com", "alicdn.com", "alipay.com", "alipayobjects.com",
    "alibaba.com", "aliyun.com", "aliyuncs.com", "dingtalk.com", "amap.com", "youku.com", "aliyundrive.com", "quark.cn",
  ],
  jd: ["jd.com", "360buyimg.com", "jdcloud.com", "jcloudcs.com"],
  pdd: ["pinduoduo.com", "yangkeduo.com", "pddpic.com"],
  weibo: ["weibo.com", "weibo.cn", "sinaimg.cn", "sinajs.cn"],
  zhihu: ["zhihu.com", "zhimg.com"],
  xiaomi: [
    "xiaomi.com", "xiaomi.net", "xiaomi.io", "mi.com", "miui.com",
    "miwifi.com", "mijia.tech", "miot-spec.org", "roborock.com", "aqara.com", "yeelight.com", "midea.com",
  ],
  microsoft: [
    "microsoft.com", "microsoftonline.com", "office.com", "office365.com", "live.com",
    "onedrive.com", "azure.com", "windowsupdate.com", "visualstudio.com", "bing.com", "msedge.net",
  ],
  steam: [
    "steampowered.com", "steamcontent.com", "steamstatic.com", "steamcommunity.com",
    "epicgames.com", "nintendo.com", "nintendo.net", "playstation.net", "xboxlive.com", "mihoyo.com", "hoyoverse.com",
  ],
  cloudflare: ["cloudflare.com", "cloudflare-dns.com", "workers.dev", "cloudflareinsights.com"],
  homelab: ["tailscale.com", "tailscale.io", "ts.net", "lan", "local"],
};
for (const [id, hosts] of Object.entries(domains)) {
  for (const host of hosts) suffixes.set(host, id as keyof typeof categories);
}

let privateDomains: readonly string[] = [];

export function setPrivateDomains(value: unknown) {
  privateDomains = Array.isArray(value)
    ? value.filter((v): v is string => typeof v === "string" && v.trim().length > 0).map((v) => v.trim().toLowerCase())
    : [];
}

export function isPrivateDomain(host: string): boolean {
  return privateDomains.some((d) => host === d || host.endsWith(`.${d}`));
}

export function classifyAppCategory(host: string) {
  let name = host.trim().replace(/\.$/, "").toLowerCase();
  if (!name.includes("]") && /^[^:]+:[^:]*$/.test(name)) name = name.slice(0, name.indexOf(":"));
  if (name.startsWith("10.") || name.startsWith("192.168.") || isPrivateDomain(name)) return categories.homelab;
  if (name.startsWith("149.154.") || name.startsWith("91.108.") || name.startsWith("95.161.")) return categories.telegram;
  if (name.includes("antigravity")) return categories.google;
  if (name.includes("weixin") || name.includes("wechat")) return categories.wechat;
  if (name.includes("douyin") || name.includes("tiktok")) return categories.douyin;
  if (name.includes("feishu") || name.includes("lark")) return categories.feishu;
  while (name) {
    const id = suffixes.get(name);
    if (id) return categories[id];
    const dot = name.indexOf(".");
    if (dot < 0) break;
    name = name.slice(dot + 1);
  }
  return categories.other;
}
