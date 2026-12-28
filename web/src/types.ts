export type AppStatus = 'pending' | 'approved' | 'rejected' | 'cancelled' | 'voided';
export type TemplateStatus = 'active' | 'disabled';

export interface User {
  id: string;
  username: string;
  display_name: string;
  status: string;
  must_change_password: boolean;
  is_super_admin: boolean;
}

export interface WorkspaceSummary {
  id: string;
  name: string;
  code: string;
  status: string;
  is_member: boolean;
  roles: string[];
  can_manage: boolean;
  can_review: boolean;
}

export interface MeResponse {
  user: User;
  workspaces: WorkspaceSummary[];
}

export interface TemplateBlock {
  type: 'text' | 'year' | 'number';
  value?: string | number;
}

export interface TemplateItem {
  id: string;
  code: string;
  name: string;
  year: number;
  start_number: number;
  status: TemplateStatus;
  blocks: TemplateBlock[];
  preview_sample: string;
  next_preview_sample?: string;
  application_count: number;
  available_count: number;
  reserved_count: number;
  allocated_count: number;
  locked: boolean;
  can_manage: boolean;
  format_template?: string;
  created_at: string;
  updated_at: string;
}

export interface ApplicationItem {
  id: string;
  workspace_id: string;
  template_id: string;
  applicant_id: string;
  applicant_name: string;
  applicant_username: string;
  number: number;
  display_snapshot: string;
  template_name_snapshot: string;
  template_year: number;
  status: AppStatus;
  reviewed_by: string;
  reviewer_name: string;
  reviewed_at: string | null;
  review_comment: string;
  cancelled_at: string | null;
  voided_by: string;
  voider_name: string;
  voided_at: string | null;
  void_reason: string;
  created_at: string;
  updated_at: string;
}

export interface TakeResult {
  id: string;
  template_id: string;
  number: number;
  display_snapshot: string;
  status: AppStatus;
  created_at: string;
  idempotent_replay?: boolean;
}

export interface Paged<T> {
  items: T[];
  page: number;
  page_size: number;
  total: number;
}

export interface WorkspaceInfo {
  id: string;
  name: string;
  code: string;
  status: string;
  is_member: boolean;
  is_admin: boolean;
  is_reviewer: boolean;
  is_super_admin: boolean;
  member_count: number;
  active_template_count: number;
  pending_count: number;
}

export interface MemberItem {
  user_id: string;
  username: string;
  display_name: string;
  status: string;
  roles: string[];
}

export interface NumberSummary {
  available: number;
  reserved: number;
  allocated: number;
  voided: number;
  blocked: number;
}

export interface NumberItem {
  id: string;
  template_id: string;
  template_name: string;
  number: number;
  status: 'available' | 'reserved' | 'allocated' | 'voided' | 'blocked';
  display_snapshot?: string;
  reserved_by?: string;
  reserved_by_name?: string;
  application_id?: string;
  application_status?: string;
  reserved_at?: string | null;
  allocated_at?: string | null;
  created_at: string;
}

export interface WorkspaceSettings {
  export_enabled: boolean;
  export_time: string;
  export_timezone: string;
  export_retention_count: number;
  next_run_at?: string | null;
}

export interface ExportJob {
  id: string;
  workspace_id: string;
  trigger_type: 'scheduled' | 'manual';
  status: 'pending' | 'running' | 'succeeded' | 'failed';
  filter: { status?: string; template_id?: string; date_from?: string; date_to?: string };
  file_name: string;
  row_count: number;
  file_size: number;
  error_message: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  has_file: boolean;
}

export interface ExportListResponse {
  items: ExportJob[];
  page: number;
  page_size: number;
  total: number;
  latest_succeeded: ExportJob | null;
  next_scheduled_at: string | null;
}

export interface AuditItem {
  id: string;
  workspace_id: string | null;
  workspace_name: string;
  actor_name: string;
  actor_username: string;
  action: string;
  target_type: string;
  target_id: string;
  reason: string;
  before: unknown;
  after: unknown;
  ip: string;
  created_at: string;
  request_id: string;
}

export interface AdminUserItem {
  id: string;
  username: string;
  display_name: string;
  status: string;
  must_change_password: boolean;
  is_super_admin: boolean;
  last_login_at: string | null;
  created_at: string;
}

export interface TestDataMember {
  workspace_id: string;
  workspace_name: string;
  workspace_code: string;
  roles: string[];
}

export interface TestDataUser {
  id: string;
  username: string;
  display_name: string;
  joined: boolean;
  workspaces: TestDataMember[];
}

export interface TestDataWorkspaceMember {
  user_id: string;
  username: string;
  display_name: string;
  roles: string[];
}

export interface TestDataWorkspace {
  id: string;
  name: string;
  code: string;
  members: TestDataWorkspaceMember[];
}

export interface TestDataResult {
  password: string;
  workspace_count: number;
  user_count: number;
  joined_user_count: number;
  unjoined_user_count: number;
  workspaces: TestDataWorkspace[];
  users: TestDataUser[];
}
