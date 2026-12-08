// Scanner / system / talkgroup configuration delivered via WS CFG/VER events.

export interface SystemConfig {
  id: number;
  systemId: number;
  label: string;
  ledColor: string;
  talkgroups: TalkgroupConfig[];
  /** Radio IDs for Call Search unit filtering; may be empty. */
  units?: UnitConfig[];
}

export interface TalkgroupConfig {
  id: number;
  talkgroupId: number;
  label: string;
  name: string;
  // The server omits empty group/tag (`json:",omitempty"`), so these are
  // genuinely absent for ungrouped/untagged talkgroups — never assume a
  // string is there, and never compare against a placeholder label.
  tag?: string;
  group?: string;
  ledColor: string; // CSS color string
  frequency?: number;
}

export interface UnitConfig {
  id: number;
  unitId: number;
  /** Apparatus / talker alias when known. */
  label?: string;
}

export interface ScannerConfig {
  systems: SystemConfig[];
  branding?: string;
  email?: string;
  version?: string;
  time12hFormat: boolean;
  showListenersCount: boolean;
  shareableLinks: boolean;
  keypadBeeps: string;
  transcriptionEnabled: boolean;
  liveTranscriptDisplay: boolean;
}
