import { httpGet, httpPost } from "../../lib/http";

export interface InfraHistoryPoint {
  ts: number;
  label: string;
  cpuPct: number;
  memPct: number;
  tempC: number;
  powerW?: number;
  rxMbps: number;
  txMbps: number;
  diskReadMBs?: number;
  diskWriteMBs?: number;
}

export interface NASVolume {
  mount: string;
  device: string;
  fsType: string;
  totalBytes: number;
  usedBytes: number;
  availBytes: number;
  usePct: number;
}

export interface NASRaidArray {
  name: string;
  level: string;
  state: string;
  healthy: boolean;
  members: string[];
  detail: string;
  syncPct?: number;
}

export interface NASDiskSMART {
  available: boolean;
  passed: boolean;
  powerMode?: string;
  powerOnHours?: number;
  powerCycles?: number;
  reallocated?: number;
  pendingSectors?: number;
  uncorrectable?: number;
  crcErrors?: number;
  wearPct?: number;
  sparePct?: number;
  mediaErrors?: number;
  dataReadTb?: number;
  dataWrittenTb?: number;
}

export interface NASDisk {
  name: string;
  model: string;
  sizeBytes: number;
  rotational: boolean;
  virtual?: boolean;
  tempC: number;
  standby?: boolean;
  readMBs: number;
  writeMBs: number;
  iops: number;
  raidArray?: string;
  smart: NASDiskSMART;
}

export interface NASShareClient {
  ip: string;
  name?: string;
  protocol: string;
  conns: number;
}

export interface NASContainer {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  running: boolean;
}

export interface NASSnapshot {
  enabled: boolean;
  online: boolean;
  error?: string;
  updatedAt: number;
  name: string;
  hostname: string;
  host: string;
  os: string;
  kernel: string;
  uptimeSec: number;
  vcpus: number;
  cpuPct: number;
  load1: number;
  load5: number;
  load15: number;
  memTotalGb: number;
  memUsedGb: number;
  memPct: number;
  swapTotalGb: number;
  swapUsedGb: number;
  gpuTempC?: number;
  nicName: string;
  rxMbps: number;
  txMbps: number;
  totalReadMBs: number;
  totalWriteMBs: number;
  volumes: NASVolume[];
  arrays: NASRaidArray[];
  disks: NASDisk[];
  shares: NASShareClient[];
  containers: NASContainer[];
  smartAvailable: boolean;
  smartPermissionNeeded: boolean;
  dockerAvailable: boolean;
  dockerPermissionNeeded: boolean;
  history: InfraHistoryPoint[];
}

export interface PVEStoragePool {
  name: string;
  type: string;
  status: string;
  totalBytes: number;
  usedBytes: number;
  availBytes: number;
  usePct: number;
}

export interface PVEGuest {
  vmid: number;
  kind: "qemu" | "lxc" | string;
  name: string;
  status: string;
  template?: boolean;
  tags?: string;
  cpus: number;
  cpuPct: number;
  memUsedGb: number;
  memMaxGb: number;
  memPct: number;
  diskMaxGb: number;
  uptimeSec: number;
  netInMbps: number;
  netOutMbps: number;
}

export interface PVESensorTemp {
  label: string;
  tempC: number;
}

export interface PVESnapshot {
  enabled: boolean;
  online: boolean;
  error?: string;
  updatedAt: number;
  name: string;
  hostname: string;
  host: string;
  pveVersion: string;
  kernel: string;
  cpuModel: string;
  cpuCores: number;
  uptimeSec: number;
  cpuPct: number;
  load1: number;
  load5: number;
  load15: number;
  memTotalGb: number;
  memUsedGb: number;
  memPct: number;
  swapTotalGb: number;
  swapUsedGb: number;
  pkgTempC: number;
  coreTempsC: number[];
  extraTemps: PVESensorTemp[];
  pkgPowerW: number;
  nicName: string;
  rxMbps: number;
  txMbps: number;
  storages: PVEStoragePool[];
  disks: NASDisk[];
  guests: PVEGuest[];
  runningCount: number;
  totalCount: number;
  history: InfraHistoryPoint[];
}

export interface InfraOverviewResp {
  ok: boolean;
  updatedAt: number;
  nas: NASSnapshot;
  pve: PVESnapshot;
}

export async function fetchInfraOverview(signal?: AbortSignal): Promise<InfraOverviewResp | null> {
  try {
    const res = await httpGet<InfraOverviewResp>("/api/v1/infra", {
      cache: "no-store",
      signal,
    });
    return res && res.ok ? res : null;
  } catch {
    return null;
  }
}

export async function refreshInfraOverview(signal?: AbortSignal): Promise<InfraOverviewResp | null> {
  try {
    const res = await httpPost<InfraOverviewResp>("/api/v1/infra/refresh", {}, { signal });
    return res && res.ok ? res : null;
  } catch {
    return null;
  }
}
