import { httpGet, httpPost } from "../../lib/http";

export type SurgeGroupKind = "select" | "smart" | "fallback" | "load-balance" | "url-test" | "subnet";

export interface SurgePolicyOption {
  name: string;
  type: string;
  isGroup: boolean;
  active: boolean;
  resolvedLeaf: string;
  latencyMs: number;
  tcpMs: number;
  tested: boolean;
  error?: string;
  avoided: boolean;
}

export interface SurgePolicyGroupItem {
  name: string;
  kind: SurgeGroupKind;
  typeLabel: string;
  selected: string;
  chain: string[];
  resolvedLeaf: string;
  latencyMs: number;
  tcpMs: number;
  tested: boolean;
  error?: string;
  avoided: string[];
  availableCount: number;
  totalCount: number;
  options: SurgePolicyOption[];
}

export interface SurgeRuleUsageRow {
  order: number;
  rule: string;
  type: string;
  pattern: string;
  policy: string;
  hits: number;
}

export interface SurgePoliciesResponse {
  ok: boolean;
  version: string;
  mode: "rule" | "global" | "direct";
  lastTestAt: number;
  avoided: string[];
  groups: SurgePolicyGroupItem[];
  rules: SurgeRuleUsageRow[];
  totalRuleHits: number;
}

export interface SurgeRuleExplainStep {
  group: string;
  reason: string;
  type: string;
  selected: string;
}

export interface SurgeRuleExplainResult {
  rule: string;
  "rule-policy": string;
  final: string;
  "final-type": string;
  steps: SurgeRuleExplainStep[];
  notes: string[];
  "rule-source"?: {
    type: string;
    file: string;
    line: number;
  };
  "matched-sub-rules": string[];
  "duration-ms": number;
}

export interface SurgeRequestTiming {
  name: string;
  ms: number;
}

export interface SurgeRequestItem {
  id: string;
  time: string;
  startTs: number;
  durationMs: number;
  clientIp: string;
  clientName: string;
  processName: string;
  processPath: string;
  host: string;
  port: number;
  url: string;
  method: string;
  rule: string;
  originalPolicy: string;
  policy: string;
  policyChain: string[];
  action: "proxy" | "direct" | "reject";
  status: "active" | "completed" | "failed" | "rejected";
  statusText: string;
  completed: boolean;
  failed: boolean;
  rejected: boolean;
  downRateMbps: number;
  upRateMbps: number;
  rateMbps: number;
  maxDownRateMbps: number;
  maxUpRateMbps: number;
  downBytes: number;
  upBytes: number;
  totalBytes: number;
  remoteAddress: string;
  takeoverMode: string;
  timingRecords: SurgeRequestTiming[];
  notes: string[];
}

export interface SurgeRequestsResponse {
  ok: boolean;
  scope: "active" | "recent";
  ts: number;
  activeCount: number;
  recentCount: number;
  failedCount: number;
  rejectedCount: number;
  items: SurgeRequestItem[];
}

export async function fetchSurgePolicies(signal?: AbortSignal): Promise<SurgePoliciesResponse | null> {
  try {
    const res = await httpGet<SurgePoliciesResponse>("/api/v1/surge/policies", {
      cache: "no-store",
      signal,
    });
    return res && res.ok ? res : null;
  } catch {
    return null;
  }
}

export async function setSurgePolicyAvoid(policy: string, avoided: boolean): Promise<{ ok: boolean; error?: string }> {
  try {
    return await httpPost<{ ok: boolean; error?: string }>("/api/v1/surge/policy-avoid", { policy, avoided });
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : "操作失败" };
  }
}

export async function resetSurgeGroupAuto(group: string): Promise<{ ok: boolean; error?: string }> {
  try {
    return await httpPost<{ ok: boolean; error?: string }>("/api/v1/surge/group-auto", { group });
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : "操作失败" };
  }
}

export async function explainSurgeRule(
  target: string,
  sourceIp?: string,
): Promise<{ ok: boolean; result?: SurgeRuleExplainResult; error?: string }> {
  try {
    return await httpPost<{ ok: boolean; result?: SurgeRuleExplainResult; error?: string }>(
      "/api/v1/surge/rule-explain",
      { target, sourceIp: sourceIp || "" },
    );
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : "规则诊断失败" };
  }
}

export async function fetchSurgeRequests(
  scope: "active" | "recent",
  signal?: AbortSignal,
): Promise<SurgeRequestsResponse | null> {
  try {
    const res = await httpGet<SurgeRequestsResponse>(`/api/v1/surge/requests?scope=${scope}`, {
      cache: "no-store",
      signal,
    });
    return res && res.ok ? res : null;
  } catch {
    return null;
  }
}
