export type StreamProtocol = "RTSP" | "RTSPS" | "MJPEG";
export type CredentialType = "none" | "basic" | "digest" | "bearer" | "in_url";

export interface Credentials {
  type: CredentialType;
  username?: string;
  password?: string;
  token?: string;
}

export interface RestreamConfig {
  id?: string;
  stream_id?: string;
  enabled: boolean;
  slug: string;
  port: number;
  require_auth: boolean;
  token?: string;
  max_clients?: number;
}

export interface StreamConfig {
  id?: string;
  name: string;
  url: string;
  protocol: StreamProtocol;
  enabled: boolean;
  tags: string[];
  credentials: Credentials;
  restream?: RestreamConfig;
  upstream_failed?: boolean;
  upstream_error?: string;
  created_at?: string;
  updated_at?: string;
}

export interface ActiveClient {
  client_id: string;
  stream_id: string;
  identity: string;
  connected_at: string;
  bytes_sent: number;
  bitrate_kbps: number;
}

export interface RestreamStatus {
  stream_id: string;
  slug: string;
  port: number;
  upstream_active: boolean;
  upstream_error?: string;
  active_clients: ActiveClient[];
  total_connections?: number;
}

export interface DiscoveredDevice {
  id: string;
  name: string;
  manufacturer: string;
  model: string;
  hardware: string;
  address: string;
  rtsp_url: string;
  profiles: string[];
}

export type StreamStatus =
  "connected" | "degraded" | "disconnected" | "unauthorized";
