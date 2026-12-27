// Mirrors web.Status / web.Device in the Go backend (app/web/status.go).
export interface Device {
  id: string;
  name: string;
  type: string;
  type_id: number;
  tech_type: string;
  state: string;
  status_text: string;
  phase: string;
  phase_id: number;
  phase_text: string;
  program: string;
  remaining_minutes: number;
  remaining: string;
  elapsed_minutes: number;
  time_completed: string;
  target_temperature: number | null;
  spinning_speed: number | null;
  energy_kwh: number | null;
  water_litres: number | null;
  signal_failure: boolean;
  signal_info: boolean;
  signal_door: boolean;
  updated_at: string;
}

export interface Status {
  version: string;
  cloud: string;
  login_required: boolean;
  miele_unavailable?: boolean;
  login_expires_at?: string;
  login_expires_soon?: boolean;
  mode: string;
  topic: string;
  updated_at: string;
  devices: Device[];
}
