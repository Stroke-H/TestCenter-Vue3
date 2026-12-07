export interface NativeInventory { items: string[]; total: number; limited: boolean }
export interface CaptureInspection {
 native_configuration?: { revision: number; sha256: string; changed: boolean }
 managed_rules_changed?: boolean
 version: string; captured_at: number; read_only: boolean; revision: number; stored_revision: number
 rules_sha256: string; rules_match: boolean; options: Record<string, string | string[] | number | boolean | null>
 option_names: NativeInventory; commands: NativeInventory; contentviews: NativeInventory; scope: string
 flow?: { id: string; type: string; modified: boolean; intercepted: boolean; replay: string | null; client: Record<string, unknown>; server: Record<string, unknown> }
}
