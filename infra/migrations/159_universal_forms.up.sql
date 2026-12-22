CREATE TABLE forms (
    id BIGSERIAL PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','paused','archived')),
    draft JSONB NOT NULL,
    published JSONB,
    revision INTEGER NOT NULL DEFAULT 1,
    version INTEGER NOT NULL DEFAULT 0,
    starts_at TIMESTAMPTZ,
    ends_at TIMESTAMPTZ,
    capacity INTEGER NOT NULL DEFAULT 0 CHECK (capacity >= 0),
    submission_count INTEGER NOT NULL DEFAULT 0 CHECK (submission_count >= 0),
    created_by BIGINT NOT NULL REFERENCES admin_users(id),
    updated_by BIGINT NOT NULL REFERENCES admin_users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (capacity = 0 OR submission_count <= capacity),
    CHECK ((version = 0 AND published IS NULL AND status IN ('draft','archived'))
        OR (version > 0 AND published IS NOT NULL AND status <> 'draft'))
);
CREATE INDEX forms_updated_idx ON forms(updated_at DESC,id DESC);

CREATE TABLE form_versions (
    form_id BIGINT NOT NULL REFERENCES forms(id),
    version INTEGER NOT NULL,
    design JSONB NOT NULL,
    published_by BIGINT NOT NULL REFERENCES admin_users(id),
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (form_id,version)
);

CREATE TABLE form_submissions (
    id BIGSERIAL PRIMARY KEY,
    form_id BIGINT NOT NULL,
    version INTEGER NOT NULL,
    receipt_no TEXT NOT NULL UNIQUE,
    user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    answers JSONB NOT NULL,
    idempotency_key TEXT,
    request_digest BYTEA,
    source TEXT NOT NULL DEFAULT 'direct',
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','contacted','completed','void')),
    note TEXT NOT NULL DEFAULT '',
    void_reason TEXT NOT NULL DEFAULT '',
    updated_by BIGINT REFERENCES admin_users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ,
    purged_at TIMESTAMPTZ,
    FOREIGN KEY (form_id, version) REFERENCES form_versions(form_id,version),
    UNIQUE (form_id,idempotency_key),
    UNIQUE (form_id,id)
);
CREATE INDEX form_submissions_time_idx ON form_submissions(form_id,created_at DESC,id DESC);
CREATE INDEX form_submissions_status_idx ON form_submissions(form_id,status,created_at DESC,id DESC);
CREATE INDEX form_submissions_owner_idx ON form_submissions(form_id,user_id,created_at DESC) WHERE user_id IS NOT NULL;
CREATE INDEX form_submissions_expiry_idx ON form_submissions(expires_at) WHERE purged_at IS NULL AND expires_at IS NOT NULL;

CREATE TABLE form_submission_keys (
    form_id BIGINT NOT NULL,
    dimension TEXT NOT NULL,
    digest BYTEA NOT NULL,
    submission_id BIGINT NOT NULL,
    FOREIGN KEY (form_id, submission_id) REFERENCES form_submissions(form_id,id) ON DELETE CASCADE,
    PRIMARY KEY (form_id,dimension,digest)
);
CREATE INDEX form_submission_keys_submission_idx ON form_submission_keys(submission_id);
