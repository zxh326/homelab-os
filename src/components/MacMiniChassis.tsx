import { useId } from "react";
import type { EthernetPort } from "../types/network";
import type { Perspective } from "./N150Chassis";

interface MacMiniChassisProps {
  size?: number;
  leads?: boolean;
  ports?: EthernetPort[];
  view?: Perspective;
  online?: boolean;
  onCamera?: (view: Perspective, manual: boolean) => void;
  select?: (id: string) => void;
}

/**
 * Photorealistic 3/4 perspective SVG of the Apple Mac mini (M4, Mac16,10):
 * compact 5x5-inch anodized silver aluminum unibody, chamfered top with subtle
 * Apple mark, recessed black thermal pedestal, front 2x USB-C + 3.5mm + LED,
 * and rear AC + RJ45 Ethernet (live link LED) + HDMI + 3x Thunderbolt 4.
 */
export function MacMiniChassis({
  size = 212,
  leads = false,
  ports = [],
  view = "front",
  online = true,
  onCamera,
  select,
}: MacMiniChassisProps) {
  const uid = useId().replace(/[^a-zA-Z0-9]/g, "");
  const eth0 = ports.find((p) => p.id.toLowerCase() === "eth0") ?? ports[0];
  const linkUp = eth0 ? eth0.status !== "down" : online;
  const isRear = view === "rear";
  const compact = size <= 44;

  // Height scales cleanly with requested width
  const width = size;
  const height = Math.round(size * (leads ? 0.68 : 0.62));

  return (
    <div
      className="relative inline-flex select-none flex-col items-center justify-center"
      style={{ width, height }}
    >
      <svg
        viewBox={leads ? "0 0 260 176" : "0 0 260 162"}
        width={width}
        height={height}
        className="overflow-visible"
        role="img"
        aria-label="Apple Mac mini (M4)"
      >
        <defs>
          {/* Ambient ground shadow */}
          <radialGradient id={`${uid}-shadow`} cx="50%" cy="50%" r="50%">
            <stop offset="0%" stopColor="#0f172a" stopOpacity="0.34" />
            <stop offset="58%" stopColor="#0f172a" stopOpacity="0.16" />
            <stop offset="100%" stopColor="#0f172a" stopOpacity="0" />
          </radialGradient>

          {/* Top brushed anodized silver deck */}
          <linearGradient id={`${uid}-top`} x1="12%" y1="0%" x2="88%" y2="100%">
            <stop offset="0%" stopColor="#f5f7fa" />
            <stop offset="32%" stopColor="#e7ebf0" />
            <stop offset="68%" stopColor="#d5dbe3" />
            <stop offset="100%" stopColor="#c5ccd6" />
          </linearGradient>

          {/* Top specular edge bevel */}
          <linearGradient id={`${uid}-bevel`} x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="#cbd2dc" />
            <stop offset="18%" stopColor="#ffffff" />
            <stop offset="50%" stopColor="#f8fafc" />
            <stop offset="82%" stopColor="#ffffff" />
            <stop offset="100%" stopColor="#bcc4cf" />
          </linearGradient>

          {/* Front/Rear anodized aluminum wall with realistic curved corner shading */}
          <linearGradient id={`${uid}-body`} x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="#9aa3b0" />
            <stop offset="6%" stopColor="#d4dae2" />
            <stop offset="15%" stopColor="#e9edf2" />
            <stop offset="50%" stopColor="#dce1e8" />
            <stop offset="85%" stopColor="#cfd6df" />
            <stop offset="94%" stopColor="#b9c1cc" />
            <stop offset="100%" stopColor="#8d96a4" />
          </linearGradient>

          {/* Vertical subtle shading overlay on body */}
          <linearGradient id={`${uid}-bodyV`} x1="0%" y1="0%" x2="0%" y2="100%">
            <stop offset="0%" stopColor="#ffffff" stopOpacity="0.35" />
            <stop offset="14%" stopColor="#ffffff" stopOpacity="0.06" />
            <stop offset="78%" stopColor="#1e293b" stopOpacity="0.04" />
            <stop offset="100%" stopColor="#0f172a" stopOpacity="0.22" />
          </linearGradient>

          {/* Recessed thermal black pedestal */}
          <linearGradient id={`${uid}-foot`} x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="#0f1217" />
            <stop offset="20%" stopColor="#262b34" />
            <stop offset="50%" stopColor="#1c2028" />
            <stop offset="80%" stopColor="#272c36" />
            <stop offset="100%" stopColor="#0d1015" />
          </linearGradient>

          {/* Rear matte black I/O insert */}
          <linearGradient id={`${uid}-io`} x1="0%" y1="0%" x2="0%" y2="100%">
            <stop offset="0%" stopColor="#14181f" />
            <stop offset="100%" stopColor="#232934" />
          </linearGradient>

          {/* Status LED glow */}
          <radialGradient id={`${uid}-led`} cx="50%" cy="50%" r="50%">
            <stop offset="0%" stopColor={online ? "#ffffff" : "#94a3b8"} stopOpacity="1" />
            <stop offset="45%" stopColor={online ? "#34d399" : "#64748b"} stopOpacity="0.85" />
            <stop offset="100%" stopColor={online ? "#10b981" : "#64748b"} stopOpacity="0" />
          </radialGradient>

          {/* Network cable sheen */}
          <linearGradient id={`${uid}-ethCable`} x1="0%" y1="0%" x2="0%" y2="100%">
            <stop offset="0%" stopColor="#3b82f6" />
            <stop offset="65%" stopColor="#2563eb" />
            <stop offset="100%" stopColor="#1d4ed8" stopOpacity="0.15" />
          </linearGradient>
          <linearGradient id={`${uid}-pwrCable`} x1="0%" y1="0%" x2="0%" y2="100%">
            <stop offset="0%" stopColor="#334155" />
            <stop offset="70%" stopColor="#1e293b" />
            <stop offset="100%" stopColor="#0f172a" stopOpacity="0.1" />
          </linearGradient>
        </defs>

        {/* Soft desk contact shadow */}
        <ellipse cx="130" cy="140" rx="92" ry="15" fill={`url(#${uid}-shadow)`} />

        {/* Subtle rear cables emerging behind chassis in Front + leads mode */}
        {leads && !isRear && !compact && (
          <g opacity="0.92">
            {/* Power cord gently curving back-left */}
            <path
              d="M 76 122 C 66 138, 60 156, 56 173"
              fill="none"
              stroke={`url(#${uid}-pwrCable)`}
              strokeWidth="4.2"
              strokeLinecap="round"
            />
            {/* Blue Ethernet patch cable curving back-right */}
            {linkUp && (
              <path
                d="M 104 126 C 98 144, 94 158, 91 174"
                fill="none"
                stroke={`url(#${uid}-ethCable)`}
                strokeWidth="3.6"
                strokeLinecap="round"
              />
            )}
          </g>
        )}

        {/* Recessed black circular thermal base (M4 Mac mini signature hover-foot) */}
        <path
          d="M 60 116 L 200 116 L 195 133 C 193 137 187 139 180 139 L 80 139 C 73 139 67 137 65 133 Z"
          fill={`url(#${uid}-foot)`}
        />
        {/* Subtle intake vent slit along bottom of pedestal */}
        <rect x="74" y="132" width="112" height="2.4" rx="1.2" fill="#07090d" opacity="0.9" />

        {/* Main M4 Mac mini aluminum chassis side/front wall */}
        <path
          d="M 42 52
             Q 42 40 56 38
             L 204 38
             Q 218 40 218 52
             L 218 112
             Q 218 128 200 128
             L 60 128
             Q 42 128 42 112 Z"
          fill={`url(#${uid}-body)`}
        />
        <path
          d="M 42 52
             Q 42 40 56 38
             L 204 38
             Q 218 40 218 52
             L 218 112
             Q 218 128 200 128
             L 60 128
             Q 42 128 42 112 Z"
          fill={`url(#${uid}-bodyV)`}
          stroke="#9aa3b2"
          strokeOpacity="0.45"
          strokeWidth="0.9"
        />

        {/* Top perspective deck (slight 3/4 tilt showing the square aluminum top) */}
        <path
          d="M 63 14
             Q 67 11 77 11
             L 183 11
             Q 193 11 197 14
             L 216 44
             Q 219 52 204 53
             L 56 53
             Q 41 52 44 44 Z"
          fill={`url(#${uid}-top)`}
          stroke={`url(#${uid}-bevel)`}
          strokeWidth="1.25"
        />

        {/* Crisp top front chamfer highlight */}
        <path
          d="M 52 52.5 L 208 52.5"
          stroke="#ffffff"
          strokeOpacity="0.82"
          strokeWidth="1.2"
          strokeLinecap="round"
        />

        {/* Subtle etched Apple silhouette in perspective on top surface */}
        {!compact && (
          <g transform="translate(130, 31) scale(0.92, 0.56)" opacity="0.22">
            {/* Leaf */}
            <path d="M 1.2 -14 C 3.8 -17.4 7.5 -18.5 7.5 -18.5 C 7.5 -18.5 8 -14.4 5.2 -11.3 C 2.6 -8.4 -0.4 -8.8 -0.4 -8.8 C -0.4 -8.8 -0.8 -11.4 1.2 -14 Z" fill="#1e293b" />
            {/* Body */}
            <path
              d="M 9.8 -3.5 C 9.8 -7.8 13.3 -9.8 13.5 -9.9 C 11.4 -12.9 8.3 -13.3 7.2 -13.4 C 4.5 -13.7 1.9 -11.8 0.5 -11.8 C -0.9 -11.8 -3 -13.4 -5.3 -13.3 C -8.3 -13.3 -11 -11.6 -12.5 -8.9 C -15.6 -3.5 -13.3 4.5 -10.3 8.9 C -8.8 11 -7.1 13.4 -4.8 13.3 C -2.5 13.2 -1.7 11.8 1 11.8 C 3.7 11.8 4.4 13.3 6.8 13.2 C 9.2 13.2 10.7 11.1 12.1 8.9 C 13.8 6.4 14.5 4 14.5 3.9 C 14.4 3.8 9.9 2.1 9.8 -3.5 Z"
              fill="#1e293b"
            />
          </g>
        )}

        {/* ==================== FRONT FACE (M4 Mac mini) ==================== */}
        {!isRear ? (
          <g>
            {/* Left-of-center: 2× Front USB-C ports (signature M4 Mac mini front I/O) */}
            <g>
              <rect x="65" y="88" width="12.5" height="5.2" rx="2.6" fill="#11161f" stroke="#8f98a6" strokeWidth="0.7" />
              <rect x="67.8" y="90" width="6.9" height="1.2" rx="0.6" fill="#475569" />

              <rect x="83" y="88" width="12.5" height="5.2" rx="2.6" fill="#11161f" stroke="#8f98a6" strokeWidth="0.7" />
              <rect x="85.8" y="90" width="6.9" height="1.2" rx="0.6" fill="#475569" />

              {/* 3.5mm Headphone jack */}
              <circle cx="106.5" cy="90.6" r="3.1" fill="#0f141c" stroke="#8f98a6" strokeWidth="0.75" />
              <circle cx="106.5" cy="90.6" r="1.4" fill="#334155" />
            </g>

            {/* Right-side: Signature pinhole power/status LED */}
            <circle cx="192" cy="90.6" r="6.5" fill={`url(#${uid}-led)`} opacity={online ? "0.7" : "0.25"} />
            <circle cx="192" cy="90.6" r="2.0" fill={online ? "#ffffff" : "#94a3b8"} />

            {/* Subtle model engraving on compact/large front */}
            {!compact && (
              <text
                x="148"
                y="93.5"
                textAnchor="middle"
                fill="#64748b"
                fillOpacity="0.55"
                fontSize="7.2"
                fontWeight="600"
                letterSpacing="0.8"
                fontFamily="-apple-system, BlinkMacSystemFont, sans-serif"
              >
                M4 · SURGE
              </text>
            )}
          </g>
        ) : (
          /* ==================== REAR FACE (M4 Mac mini I/O) ==================== */
          <g>
            {/* Recessed rear I/O strip */}
            <rect
              x="54"
              y="74"
              width="152"
              height="34"
              rx="8"
              fill={`url(#${uid}-io)`}
              stroke="#64748b"
              strokeOpacity="0.4"
              strokeWidth="0.9"
            />

            {/* AC Power Figure-8 socket */}
            <g transform="translate(65, 84)">
              <rect x="0" y="0" width="22" height="14" rx="7" fill="#090c10" stroke="#3f4756" strokeWidth="0.8" />
              <circle cx="7" cy="7" r="2.2" fill="#94a3b8" />
              <circle cx="15" cy="7" r="2.2" fill="#94a3b8" />
            </g>

            {/* Gigabit / 10G Ethernet RJ45 (clickable -> selects eth0) */}
            <g
              transform="translate(97, 81)"
              className={select ? "cursor-pointer" : undefined}
              onClick={(e) => {
                if (!select) return;
                e.stopPropagation();
                select("eth0");
              }}
            >
              <rect
                x="0"
                y="0"
                width="24"
                height="20"
                rx="2.5"
                fill="#0b0f16"
                stroke={linkUp ? "#3b82f6" : "#475569"}
                strokeWidth="1.1"
              />
              {/* Metallic RJ45 inner contacts */}
              <rect x="3.5" y="4" width="17" height="12" rx="1.5" fill="#18202c" />
              <g stroke="#d97706" strokeWidth="0.8" opacity="0.85">
                <line x1="6.5" y1="5" x2="6.5" y2="9" />
                <line x1="9" y1="5" x2="9" y2="9" />
                <line x1="11.5" y1="5" x2="11.5" y2="9" />
                <line x1="14" y1="5" x2="14" y2="9" />
                <line x1="16.5" y1="5" x2="16.5" y2="9" />
              </g>
              {/* Live Link & Activity LEDs */}
              <circle cx="4.5" cy="17.2" r="1.5" fill={linkUp ? "#22c55e" : "#334155"} />
              <circle cx="19.5" cy="17.2" r="1.5" fill={linkUp ? "#f59e0b" : "#334155"} />
            </g>

            {/* HDMI Port */}
            <g transform="translate(130, 86)">
              <path
                d="M 1 1 L 21 1 L 21 6.5 L 18 10 L 4 10 L 1 6.5 Z"
                fill="#090c10"
                stroke="#475569"
                strokeWidth="0.85"
              />
              <rect x="4.5" y="4.5" width="13" height="1.6" rx="0.6" fill="#64748b" />
            </g>

            {/* 3× Thunderbolt 4 (USB-C) ports */}
            <g transform="translate(160, 88)">
              {[0, 14, 28].map((dx) => (
                <g key={dx} transform={`translate(${dx}, 0)`}>
                  <rect x="0" y="0" width="10.5" height="4.8" rx="2.4" fill="#090c10" stroke="#64748b" strokeWidth="0.75" />
                  <rect x="2.3" y="1.8" width="5.9" height="1.1" rx="0.5" fill="#475569" />
                </g>
              ))}
            </g>

            {/* Rear leads when plugged in */}
            {leads && !compact && (
              <g>
                <path
                  d="M 76 98 C 72 128, 66 150, 62 174"
                  fill="none"
                  stroke={`url(#${uid}-pwrCable)`}
                  strokeWidth="4.4"
                  strokeLinecap="round"
                />
                {linkUp && (
                  <path
                    d="M 109 101 C 107 132, 102 152, 98 174"
                    fill="none"
                    stroke={`url(#${uid}-ethCable)`}
                    strokeWidth="3.8"
                    strokeLinecap="round"
                  />
                )}
              </g>
            )}
          </g>
        )}
      </svg>

      {/* Interactive Front / Rear flip pill when camera callback is wired (Hardware page) */}
      {onCamera && !compact && (
        <div className="mt-1 inline-flex items-center gap-1 rounded-full border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-0.5 text-[11px] shadow-xs">
          <button
            type="button"
            onClick={() => onCamera("front", true)}
            className={`rounded-full px-2.5 py-0.5 font-medium transition ${
              !isRear ? "bg-[var(--u5-blue)] text-white" : "text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
            }`}
          >
            正面
          </button>
          <button
            type="button"
            onClick={() => onCamera("rear", true)}
            className={`rounded-full px-2.5 py-0.5 font-medium transition ${
              isRear ? "bg-[var(--u5-blue)] text-white" : "text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
            }`}
          >
            背面网口
          </button>
        </div>
      )}
    </div>
  );
}
