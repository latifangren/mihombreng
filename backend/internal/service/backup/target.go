package backup

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"mihombreng/pkg/ssrfguard"
)

// Target defines the interface for remote backup targets
type Target interface {
	Name() string
	Type() string
	TestConnection() error
	Upload(filename string, reader io.Reader) error
	List() ([]RemoteEntry, error)
	Delete(filename string) error
	GetLastSync() SyncStatus
}

type RemoteEntry struct {
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type SyncStatus struct {
	LastSyncTime  string `json:"last_sync_time"`
	LastSyncError string `json:"last_sync_error"`
	SyncCount     int    `json:"sync_count"`
	TotalUploaded int64  `json:"total_uploaded"`
}

type TargetConfig struct {
	Name     string `yaml:"name"`
	Type     string `yaml:"type"`
	URL      string `yaml:"url"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	Enabled  bool   `yaml:"enabled"`
	// AllowPrivateFetch mirrors api.allow_private_fetch.
	AllowPrivateFetch bool `yaml:"-"`
}

func NewTarget(cfg TargetConfig) (Target, error) {
	switch cfg.Type {
	case "webdav":
		opts := ssrfguard.Options{
			AllowPrivate:               cfg.AllowPrivateFetch,
			AllowLoopback:              true,
			RequireHTTPSUnlessLoopback: true,
		}
		if _, err := opts.ValidateURL(cfg.URL); err != nil {
			return nil, fmt.Errorf("invalid webdav target URL: %w", err)
		}
		return NewWebDAVTarget(cfg), nil
	default:
		return nil, fmt.Errorf("unsupported target type: %s", cfg.Type)
	}
}

// SyncRecord tracks sync operations for reporting
type SyncRecord struct {
	StartTime time.Time
	EndTime   time.Time
	Filename  string
	Bytes     int64
	Error     error
}

// validRemoteFilename rejects path separators in names sent to a target.
func validRemoteFilename(filename string) bool {
	return filename != "" && filename == filepath.Base(filename) &&
		!strings.Contains(filename, "/") && strings.HasSuffix(filename, ".tar.gz")
}
