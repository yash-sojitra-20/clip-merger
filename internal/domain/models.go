package domain

import (
	"encoding/json"
	"time"
)

// UserRole enumerates account permission levels.
type UserRole string

const (
	UserRoleUser  UserRole = "user"
	UserRoleAdmin UserRole = "admin"
)

// StorageProvider identifies where a video asset is stored.
type StorageProvider string

const (
	StorageProviderLocal  StorageProvider = "local"
	StorageProviderGDrive StorageProvider = "gdrive"
	StorageProviderS3     StorageProvider = "s3"
)

// ClipSourceType identifies how a source clip entered the pipeline.
type ClipSourceType string

const (
	ClipSourceUpload ClipSourceType = "upload"
	ClipSourceGDrive ClipSourceType = "gdrive"
	ClipSourceLocal  ClipSourceType = "local"
)

// ClipStatus represents the lifecycle state of an ingested clip.
type ClipStatus string

const (
	ClipStatusUploaded ClipStatus = "uploaded"
	ClipStatusProbed   ClipStatus = "probed"
	ClipStatusFailed   ClipStatus = "failed"
	ClipStatusArchived ClipStatus = "archived"
)

// JobSourceType identifies the input origin of a merge job.
type JobSourceType string

const (
	JobSourceAPIUpload JobSourceType = "api_upload"
	JobSourceGDrive    JobSourceType = "gdrive"
	JobSourceMixed     JobSourceType = "mixed"
	JobSourceLocal     JobSourceType = "local"
)

// JobStatus represents the execution state of a merge job.
type JobStatus string

const (
	JobStatusPending    JobStatus = "pending"
	JobStatusIngesting  JobStatus = "ingesting"
	JobStatusProcessing JobStatus = "processing"
	JobStatusCompleted  JobStatus = "completed"
	JobStatusFailed     JobStatus = "failed"
	JobStatusCancelled  JobStatus = "cancelled"
)

// PublishPlatform identifies a supported social publishing target.
type PublishPlatform string

const (
	PublishPlatformYouTubeShorts PublishPlatform = "youtube_shorts"
	PublishPlatformYouTubeVideo  PublishPlatform = "youtube_video"
)

// PrivacyStatus defines visibility on the target social platform.
type PrivacyStatus string

const (
	PrivacyPrivate  PrivacyStatus = "private"
	PrivacyUnlisted PrivacyStatus = "unlisted"
	PrivacyPublic   PrivacyStatus = "public"
)

// PublishStatus tracks upload progress for a social publishing record.
type PublishStatus string

const (
	PublishStatusPending   PublishStatus = "pending"
	PublishStatusUploading PublishStatus = "uploading"
	PublishStatusPublished PublishStatus = "published"
	PublishStatusFailed    PublishStatus = "failed"
)

// User represents a multi-user account owning clips, jobs, and publish records.
type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	PasswordHash *string   `json:"-"`
	Role         UserRole  `json:"role"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Clip represents a raw video clip along with storage location and ffprobe metadata.
type Clip struct {
	ID               string          `json:"id"`
	UserID           string          `json:"user_id"`
	SourceType       ClipSourceType  `json:"source_type"`
	ExternalFileID   *string         `json:"external_file_id,omitempty"`
	OriginalFilename string          `json:"original_filename"`
	StorageProvider  StorageProvider `json:"storage_provider"`
	StoragePath      string          `json:"storage_path"`
	MimeType         string          `json:"mime_type"`
	FileSizeBytes    int64           `json:"file_size_bytes"`
	ChecksumSHA256   *string         `json:"checksum_sha256,omitempty"`
	DurationMS       *int64          `json:"duration_ms,omitempty"`
	Width            *int            `json:"width,omitempty"`
	Height           *int            `json:"height,omitempty"`
	FPS              *float64        `json:"fps,omitempty"`
	VideoCodec       *string         `json:"video_codec,omitempty"`
	AudioCodec       *string         `json:"audio_codec,omitempty"`
	HasAudio         bool            `json:"has_audio"`
	BitrateBPS       *int64          `json:"bitrate_bps,omitempty"`
	ProbeRawJSON     json.RawMessage `json:"probe_raw_json,omitempty"`
	Status           ClipStatus      `json:"status"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// ClipProbeMetadata carries technical stream attributes extracted by ffprobe.
type ClipProbeMetadata struct {
	DurationMS   int64
	Width        int
	Height       int
	FPS          float64
	VideoCodec   string
	AudioCodec   *string
	HasAudio     bool
	BitrateBPS   *int64
	ProbeRawJSON json.RawMessage
}

// MergeJob represents a video ranking, concatenation, and overlay processing job.
type MergeJob struct {
	ID                    string          `json:"id"`
	UserID                string          `json:"user_id"`
	Title                 string          `json:"title"`
	Description           string          `json:"description"`
	SourceType            JobSourceType   `json:"source_type"`
	SourceFolderID        *string         `json:"source_folder_id,omitempty"`
	BatchDate             *time.Time      `json:"batch_date,omitempty"`
	IdempotencyKey        *string         `json:"idempotency_key,omitempty"`
	Status                JobStatus       `json:"status"`
	OutputFormat          string          `json:"output_format"`
	TargetWidth           int             `json:"target_width"`
	TargetHeight          int             `json:"target_height"`
	TargetFPS             int             `json:"target_fps"`
	OutputStorageProvider StorageProvider `json:"output_storage_provider"`
	OutputStoragePath     *string         `json:"output_storage_path,omitempty"`
	OutputDurationMS      *int64          `json:"output_duration_ms,omitempty"`
	OutputSizeBytes       *int64          `json:"output_size_bytes,omitempty"`
	ErrorMessage          *string         `json:"error_message,omitempty"`
	RetryCount            int             `json:"retry_count"`
	StartedAt             *time.Time      `json:"started_at,omitempty"`
	CompletedAt           *time.Time      `json:"completed_at,omitempty"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

// JobClip assigns a clip to a merge job with explicit rank ordering and trim bounds.
type JobClip struct {
	ID           string    `json:"id"`
	JobID        string    `json:"job_id"`
	ClipID       string    `json:"clip_id"`
	RankPosition int       `json:"rank_position"`
	RankScore    *float64  `json:"rank_score,omitempty"`
	TrimStartMS  int64     `json:"trim_start_ms"`
	TrimEndMS    *int64    `json:"trim_end_ms,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// TextOverlay defines an FFmpeg drawtext overlay for a job or specific job_clip.
type TextOverlay struct {
	ID            string    `json:"id"`
	JobID         string    `json:"job_id"`
	JobClipID     *string   `json:"job_clip_id,omitempty"`
	TextContent   string    `json:"text_content"`
	FontFamily    string    `json:"font_family"`
	FontSize      int       `json:"font_size"`
	FontColor     string    `json:"font_color"`
	BoxEnabled    bool      `json:"box_enabled"`
	BoxColor      string    `json:"box_color"`
	BoxBorderW    int       `json:"box_border_w"`
	PositionX     string    `json:"position_x"`
	PositionY     string    `json:"position_y"`
	StartOffsetMS int64     `json:"start_offset_ms"`
	EndOffsetMS   *int64    `json:"end_offset_ms,omitempty"`
	LayerOrder    int       `json:"layer_order"`
	CreatedAt     time.Time `json:"created_at"`
}

// PublishRecord tracks social media upload metadata and status for a completed job.
type PublishRecord struct {
	ID              string          `json:"id"`
	JobID           string          `json:"job_id"`
	UserID          string          `json:"user_id"`
	Platform        PublishPlatform `json:"platform"`
	PlatformVideoID *string         `json:"platform_video_id,omitempty"`
	PlatformURL     *string         `json:"platform_url,omitempty"`
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	Tags            []string        `json:"tags"`
	PrivacyStatus   PrivacyStatus   `json:"privacy_status"`
	Status          PublishStatus   `json:"status"`
	ErrorMessage    *string         `json:"error_message,omitempty"`
	ScheduledFor    *time.Time      `json:"scheduled_for,omitempty"`
	PublishedAt     *time.Time      `json:"published_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// JobEvent records an immutable pipeline stage transition for observability.
type JobEvent struct {
	ID        int64           `json:"id"`
	JobID     string          `json:"job_id"`
	EventType string          `json:"event_type"`
	Message   string          `json:"message"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}
