CREATE TABLE users (
  id TEXT PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL,
  display_name TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  must_change_password INTEGER NOT NULL DEFAULT 1 CHECK (must_change_password IN (0, 1)),
  token_version INTEGER NOT NULL DEFAULT 1,
  last_login_at INTEGER,
  created_by TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE system_roles (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK (role = 'super_admin'),
  PRIMARY KEY (user_id, role)
);

CREATE TABLE workspaces (
  id TEXT PRIMARY KEY,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE workspace_members (
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, user_id)
);
CREATE INDEX idx_members_user ON workspace_members(user_id, workspace_id);

CREATE TABLE workspace_member_roles (
  workspace_id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('workspace_admin', 'reviewer')),
  PRIMARY KEY (workspace_id, user_id, role),
  FOREIGN KEY (workspace_id, user_id) REFERENCES workspace_members(workspace_id, user_id) ON DELETE CASCADE
);

CREATE TABLE workspace_settings (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE RESTRICT,
  export_enabled INTEGER NOT NULL DEFAULT 0 CHECK (export_enabled IN (0, 1)),
  export_time TEXT NOT NULL DEFAULT '18:00',
  export_timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
  export_retention_count INTEGER NOT NULL DEFAULT 10 CHECK (export_retention_count BETWEEN 1 AND 100),
  updated_at INTEGER NOT NULL
);

CREATE TABLE number_templates (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
  code TEXT NOT NULL,
  name TEXT NOT NULL,
  year INTEGER NOT NULL CHECK (year BETWEEN 1900 AND 9999),
  format_template TEXT NOT NULL,
  format_blocks TEXT NOT NULL,
  start_number INTEGER NOT NULL DEFAULT 1 CHECK (start_number > 0),
  status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  created_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (workspace_id, code),
  UNIQUE (workspace_id, format_template),
  UNIQUE (id, workspace_id)
);
CREATE INDEX idx_templates_ws_year_status ON number_templates(workspace_id, year, status);

CREATE TABLE number_sequences (
  workspace_id TEXT NOT NULL,
  template_id TEXT NOT NULL,
  next_number INTEGER NOT NULL CHECK (next_number >= 0),
  PRIMARY KEY (workspace_id, template_id),
  FOREIGN KEY (template_id, workspace_id) REFERENCES number_templates(id, workspace_id) ON DELETE RESTRICT
);

CREATE TABLE applications (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
  template_id TEXT NOT NULL,
  applicant_id TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  number INTEGER NOT NULL CHECK (number > 0),
  display_snapshot TEXT NOT NULL,
  template_format_snapshot TEXT NOT NULL,
  placeholder_snapshots TEXT NOT NULL,
  template_name_snapshot TEXT NOT NULL,
  template_year INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled', 'voided')),
  reviewed_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
  reviewed_at INTEGER,
  review_comment TEXT NOT NULL DEFAULT '',
  cancelled_at INTEGER,
  voided_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
  voided_at INTEGER,
  void_reason TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  FOREIGN KEY (template_id, workspace_id) REFERENCES number_templates(id, workspace_id) ON DELETE RESTRICT
);
CREATE INDEX idx_apps_ws_status_created ON applications(workspace_id, status, created_at);
CREATE INDEX idx_apps_ws_applicant_created ON applications(workspace_id, applicant_id, created_at);
CREATE INDEX idx_apps_ws_tpl_status_num ON applications(workspace_id, template_id, status, number);
CREATE INDEX idx_apps_ws_created_id ON applications(workspace_id, created_at, id);
CREATE UNIQUE INDEX uq_apps_idempotency ON applications(workspace_id, applicant_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE document_numbers (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  template_id TEXT NOT NULL,
  number INTEGER NOT NULL CHECK (number > 0),
  status TEXT NOT NULL CHECK (status IN ('available', 'reserved', 'allocated', 'voided', 'blocked')),
  reserved_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
  reserved_at INTEGER,
  allocated_at INTEGER,
  application_id TEXT REFERENCES applications(id) ON DELETE RESTRICT DEFERRABLE INITIALLY DEFERRED,
  display_snapshot TEXT,
  status_reason TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (workspace_id, template_id, number),
  FOREIGN KEY (template_id, workspace_id) REFERENCES number_templates(id, workspace_id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX uq_doc_numbers_active_display ON document_numbers(workspace_id, display_snapshot) WHERE status IN ('reserved', 'allocated', 'voided') AND display_snapshot IS NOT NULL;
CREATE INDEX idx_doc_numbers_pool ON document_numbers(workspace_id, template_id, status, number);

CREATE TABLE audit_logs (
  id TEXT PRIMARY KEY,
  workspace_id TEXT REFERENCES workspaces(id) ON DELETE RESTRICT,
  actor_id TEXT REFERENCES users(id) ON DELETE RESTRICT,
  action TEXT NOT NULL,
  target_type TEXT NOT NULL DEFAULT '',
  target_id TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  before_json TEXT NOT NULL DEFAULT '{}',
  after_json TEXT NOT NULL DEFAULT '{}',
  ip TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  request_id TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_audit_ws_created ON audit_logs(workspace_id, created_at);
CREATE INDEX idx_audit_actor_created ON audit_logs(actor_id, created_at);
CREATE INDEX idx_audit_action_created ON audit_logs(action, created_at);

CREATE TABLE export_jobs (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE RESTRICT,
  trigger_type TEXT NOT NULL CHECK (trigger_type IN ('scheduled', 'manual')),
  status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
  filter_json TEXT NOT NULL DEFAULT '{}',
  snapshot_cutoff_at INTEGER NOT NULL,
  file_name TEXT NOT NULL DEFAULT '',
  file_path TEXT,
  row_count INTEGER NOT NULL DEFAULT 0,
  file_size INTEGER NOT NULL DEFAULT 0,
  error_message TEXT NOT NULL DEFAULT '',
  requested_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
  started_at INTEGER,
  finished_at INTEGER,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX uq_export_jobs_one_active_per_ws ON export_jobs(workspace_id) WHERE status IN ('pending', 'running');
CREATE INDEX idx_export_jobs_ws_created ON export_jobs(workspace_id, created_at);
