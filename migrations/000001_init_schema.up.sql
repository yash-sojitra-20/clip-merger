CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Trigger helper to automatically maintain updated_at timestamps.
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Multi-user account table.
CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL UNIQUE,
    name          TEXT NOT NULL DEFAULT '',
    password_hash TEXT,
    role          TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    is_active     BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TRIGGER trg_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- Source video clips uploaded via API or ingested from Google Drive / local disk.
CREATE TABLE clips (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source_type       TEXT NOT NULL DEFAULT 'upload' CHECK (source_type IN ('gdrive', 'upload', 'local')),
    external_file_id  TEXT,
    original_filename TEXT NOT NULL,
    storage_provider  TEXT NOT NULL DEFAULT 'local' CHECK (storage_provider IN ('local', 'gdrive', 's3')),
    storage_path      TEXT NOT NULL,
    mime_type         TEXT NOT NULL DEFAULT '',
    file_size_bytes   BIGINT NOT NULL DEFAULT 0 CHECK (file_size_bytes >= 0),
    checksum_sha256   TEXT,
    duration_ms       BIGINT CHECK (duration_ms IS NULL OR duration_ms >= 0),
    width             INT CHECK (width IS NULL OR width > 0),
    height            INT CHECK (height IS NULL OR height > 0),
    fps               NUMERIC(8, 3) CHECK (fps IS NULL OR fps > 0),
    video_codec       TEXT,
    audio_codec       TEXT,
    has_audio         BOOLEAN NOT NULL DEFAULT false,
    bitrate_bps       BIGINT CHECK (bitrate_bps IS NULL OR bitrate_bps >= 0),
    probe_raw_json    JSONB,
    status            TEXT NOT NULL DEFAULT 'uploaded' CHECK (status IN ('uploaded', 'probed', 'failed', 'archived')),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_clips_user_source_external_id
    ON clips (user_id, source_type, external_file_id)
    WHERE external_file_id IS NOT NULL;

CREATE INDEX idx_clips_user_created_at
    ON clips (user_id, created_at DESC);

CREATE INDEX idx_clips_user_checksum
    ON clips (user_id, checksum_sha256)
    WHERE checksum_sha256 IS NOT NULL;

CREATE INDEX idx_clips_status
    ON clips (status);

CREATE TRIGGER trg_clips_updated_at
    BEFORE UPDATE ON clips
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- Video merge & FFmpeg processing jobs.
CREATE TABLE merge_jobs (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                 UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title                   TEXT NOT NULL,
    description             TEXT NOT NULL DEFAULT '',
    source_type             TEXT NOT NULL DEFAULT 'api_upload' CHECK (source_type IN ('gdrive', 'api_upload', 'mixed', 'local')),
    source_folder_id        TEXT,
    batch_date              DATE,
    idempotency_key         TEXT,
    status                  TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ingesting', 'processing', 'completed', 'failed', 'cancelled')),
    output_format           TEXT NOT NULL DEFAULT 'mp4',
    target_width            INT NOT NULL DEFAULT 1080 CHECK (target_width > 0),
    target_height           INT NOT NULL DEFAULT 1920 CHECK (target_height > 0),
    target_fps              INT NOT NULL DEFAULT 30 CHECK (target_fps > 0),
    output_storage_provider TEXT NOT NULL DEFAULT 'local' CHECK (output_storage_provider IN ('local', 'gdrive', 's3')),
    output_storage_path     TEXT,
    output_duration_ms      BIGINT CHECK (output_duration_ms IS NULL OR output_duration_ms >= 0),
    output_size_bytes       BIGINT CHECK (output_size_bytes IS NULL OR output_size_bytes >= 0),
    error_message           TEXT,
    retry_count             INT NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    started_at              TIMESTAMPTZ,
    completed_at            TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_merge_jobs_user_idempotency
    ON merge_jobs (user_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_merge_jobs_user_status_created_at
    ON merge_jobs (user_id, status, created_at DESC);

CREATE INDEX idx_merge_jobs_user_batch_date
    ON merge_jobs (user_id, batch_date)
    WHERE batch_date IS NOT NULL;

CREATE TRIGGER trg_merge_jobs_updated_at
    BEFORE UPDATE ON merge_jobs
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- Ordered clip selection, ranking, and trim range per merge job.
CREATE TABLE job_clips (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id        UUID NOT NULL REFERENCES merge_jobs(id) ON DELETE CASCADE,
    clip_id       UUID NOT NULL REFERENCES clips(id) ON DELETE RESTRICT,
    rank_position INT NOT NULL CHECK (rank_position > 0),
    rank_score    DOUBLE PRECISION,
    trim_start_ms BIGINT NOT NULL DEFAULT 0 CHECK (trim_start_ms >= 0),
    trim_end_ms   BIGINT CHECK (trim_end_ms IS NULL OR trim_end_ms > trim_start_ms),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_job_clips_job_rank UNIQUE (job_id, rank_position)
);

CREATE INDEX idx_job_clips_clip_id
    ON job_clips (clip_id);

-- Dynamic FFmpeg drawtext overlay definitions (scoped to a job_clip or the whole job).
CREATE TABLE text_overlays (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id          UUID NOT NULL REFERENCES merge_jobs(id) ON DELETE CASCADE,
    job_clip_id     UUID REFERENCES job_clips(id) ON DELETE CASCADE,
    text_content    TEXT NOT NULL,
    font_family     TEXT NOT NULL DEFAULT 'DejaVu Sans',
    font_size       INT NOT NULL DEFAULT 36 CHECK (font_size > 0),
    font_color      TEXT NOT NULL DEFAULT '#FFFFFF',
    box_enabled     BOOLEAN NOT NULL DEFAULT true,
    box_color       TEXT NOT NULL DEFAULT '#000000@0.6',
    box_border_w    INT NOT NULL DEFAULT 10 CHECK (box_border_w >= 0),
    position_x      TEXT NOT NULL DEFAULT '(w-text_w)/2',
    position_y      TEXT NOT NULL DEFAULT 'h-th-40',
    start_offset_ms BIGINT NOT NULL DEFAULT 0 CHECK (start_offset_ms >= 0),
    end_offset_ms   BIGINT CHECK (end_offset_ms IS NULL OR end_offset_ms > start_offset_ms),
    layer_order     INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_text_overlays_job_layer
    ON text_overlays (job_id, layer_order);

CREATE INDEX idx_text_overlays_job_clip
    ON text_overlays (job_clip_id)
    WHERE job_clip_id IS NOT NULL;

-- Social media publishing records (YouTube Shorts / Videos).
CREATE TABLE publish_records (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id            UUID NOT NULL REFERENCES merge_jobs(id) ON DELETE CASCADE,
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform          TEXT NOT NULL DEFAULT 'youtube_shorts' CHECK (platform IN ('youtube_shorts', 'youtube_video')),
    platform_video_id TEXT,
    platform_url      TEXT,
    title             TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    tags              JSONB NOT NULL DEFAULT '[]'::jsonb,
    privacy_status    TEXT NOT NULL DEFAULT 'private' CHECK (privacy_status IN ('private', 'unlisted', 'public')),
    status            TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'uploading', 'published', 'failed')),
    error_message     TEXT,
    scheduled_for     TIMESTAMPTZ,
    published_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_publish_records_job_status
    ON publish_records (job_id, status);

CREATE INDEX idx_publish_records_user_created_at
    ON publish_records (user_id, created_at DESC);

CREATE TRIGGER trg_publish_records_updated_at
    BEFORE UPDATE ON publish_records
    FOR EACH ROW
    EXECUTE FUNCTION set_updated_at();

-- Immutable pipeline audit log for stage transitions.
CREATE TABLE job_events (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id     UUID NOT NULL REFERENCES merge_jobs(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    message    TEXT NOT NULL DEFAULT '',
    metadata   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_job_events_job_created_at
    ON job_events (job_id, created_at DESC);
