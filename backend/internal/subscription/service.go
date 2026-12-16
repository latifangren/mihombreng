package subscription

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	proxylib "mihombreng/internal/converter"
	"mihombreng/pkg/logger"
	"mihombreng/pkg/safepath"
	"mihombreng/pkg/ssrfguard"

	"gopkg.in/yaml.v3"
)

type Subscription struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	URL              string `json:"url"`
	ProviderFilename string `json:"provider_filename"`
	ProviderPath     string `json:"provider_path"`
	UpdateInterval   int    `json:"update_interval"`
	Enabled          bool   `json:"enabled"`
	Status           string `json:"status"`
	LastRefreshAt    string `json:"last_refresh_at,omitempty"`
	LastSuccessAt    string `json:"last_success_at,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	ProxyCount       int    `json:"proxy_count"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type CreateInput struct {
	Name             string `json:"name"`
	URL              string `json:"url"`
	ProviderFilename string `json:"provider_filename"`
	UpdateInterval   int    `json:"update_interval"`
	Enabled          bool   `json:"enabled"`
}

type UpdateInput struct {
	Name             string `json:"name"`
	URL              string `json:"url"`
	ProviderFilename string `json:"provider_filename"`
	UpdateInterval   int    `json:"update_interval"`
	Enabled          bool   `json:"enabled"`
}

type Service struct {
	mu                sync.Mutex
	storePath         string
	workingDir        string
	providerDir       string
	allowPrivateFetch bool
}

// SetAllowPrivateFetch mirrors api.allow_private_fetch from app config.
func (s *Service) SetAllowPrivateFetch(allow bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowPrivateFetch = allow
}

func (s *Service) fetchOptions() ssrfguard.Options {
	return ssrfguard.Options{AllowPrivate: s.allowPrivateFetch, Timeout: 30 * time.Second}
}

func NewService(workingDir string) *Service {
	return &Service{
		storePath:   filepath.Join(workingDir, "subscriptions.json"),
		workingDir:  workingDir,
		providerDir: filepath.Join(workingDir, "proxy_providers"),
	}
}

func (s *Service) List() ([]Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.load()
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].CreatedAt > items[j].CreatedAt
	})
	return items, nil
}

func (s *Service) Get(id string) (*Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.load()
	if err != nil {
		return nil, err
	}
	idx := s.findIndex(items, id)
	if idx < 0 {
		return nil, fmt.Errorf("subscription not found")
	}
	item := items[idx]
	return &item, nil
}

func (s *Service) Create(input CreateInput) (*Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	items, err := s.load()
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	providerFilename := normalizeFilename(input.ProviderFilename)
	if providerFilename == "" {
		providerFilename = slugify(input.Name) + ".yaml"
	}
	item := Subscription{
		ID:               fmt.Sprintf("sub_%d", time.Now().UnixNano()),
		Name:             strings.TrimSpace(input.Name),
		URL:              strings.TrimSpace(input.URL),
		ProviderFilename: providerFilename,
		ProviderPath:     filepath.ToSlash(filepath.Join("proxy_providers", providerFilename)),
		UpdateInterval:   normalizeInterval(input.UpdateInterval),
		Enabled:          input.Enabled,
		Status:           "draft",
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.validate(item, items, ""); err != nil {
		return nil, err
	}
	if err := s.writeProviderFile(item); err != nil {
		return nil, err
	}
	items = append(items, item)
	if err := s.save(items); err != nil {
		return nil, err
	}

	if _, err := s.refreshLocked(items, item.ID); err == nil {
		items, _ = s.load()
		idx := s.findIndex(items, item.ID)
		if idx >= 0 {
			item = items[idx]
		}
	}

	return &item, nil
}

func (s *Service) Update(id string, input UpdateInput) (*Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.load()
	if err != nil {
		return nil, err
	}
	idx := s.findIndex(items, id)
	if idx < 0 {
		return nil, fmt.Errorf("subscription not found")
	}

	current := items[idx]
	updated := current
	updated.Name = strings.TrimSpace(input.Name)
	updated.URL = strings.TrimSpace(input.URL)
	updated.Enabled = input.Enabled
	updated.UpdateInterval = normalizeInterval(input.UpdateInterval)
	providerFilename := normalizeFilename(input.ProviderFilename)
	if providerFilename == "" {
		providerFilename = current.ProviderFilename
	}
	updated.ProviderFilename = providerFilename
	updated.ProviderPath = filepath.ToSlash(filepath.Join("proxy_providers", providerFilename))
	updated.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := s.validate(updated, items, id); err != nil {
		return nil, err
	}
	if current.ProviderFilename != updated.ProviderFilename {
		if oldPath, err := safepath.SafeJoin(s.providerDir, current.ProviderFilename); err == nil {
			_ = os.Remove(oldPath)
		}
	}
	if err := s.writeProviderFile(updated); err != nil {
		return nil, err
	}
	items[idx] = updated
	if err := s.save(items); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.load()
	if err != nil {
		return err
	}
	idx := s.findIndex(items, id)
	if idx < 0 {
		return fmt.Errorf("subscription not found")
	}
	item := items[idx]
	items = append(items[:idx], items[idx+1:]...)
	if err := s.save(items); err != nil {
		return err
	}
	if providerPath, err := safepath.SafeJoin(s.providerDir, item.ProviderFilename); err == nil {
		_ = os.Remove(providerPath)
	}
	return nil
}

func (s *Service) Refresh(id string) (*Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.load()
	if err != nil {
		return nil, err
	}
	return s.refreshLocked(items, id)
}

func (s *Service) refreshLocked(items []Subscription, id string) (*Subscription, error) {
	idx := s.findIndex(items, id)
	if idx < 0 {
		return nil, fmt.Errorf("subscription not found")
	}
	item := items[idx]
	item.LastRefreshAt = time.Now().UTC().Format(time.RFC3339)
	item.UpdatedAt = item.LastRefreshAt

	count, err := s.fetchProxyCount(item.URL)
	if err != nil {
		item.Status = "error"
		item.LastError = err.Error()
		items[idx] = item
		if saveErr := s.save(items); saveErr != nil {
			return nil, saveErr
		}
		return &item, nil
	}

	item.ProxyCount = count
	item.Status = "healthy"
	item.LastError = ""
	item.LastSuccessAt = item.LastRefreshAt
	if err := s.writeProviderFile(item); err != nil {
		return nil, err
	}
	items[idx] = item
	if err := s.save(items); err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Service) fetchProxyCount(rawURL string) (int, error) {
	opts := s.fetchOptions()
	if _, err := opts.ValidateURL(rawURL); err != nil {
		return 0, fmt.Errorf("invalid subscription URL: %w", err)
	}
	client := ssrfguard.NewClient(opts)
	resp, err := client.Get(rawURL)
	if err != nil {
		return 0, fmt.Errorf("failed to fetch subscription: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("subscription returned status %d", resp.StatusCode)
	}
	body, err := ssrfguard.ReadAllLimited(resp.Body, ssrfguard.MaxFetchBytes)
	if err != nil {
		return 0, fmt.Errorf("failed to read subscription body: %w", err)
	}
	proxies, err := proxylib.ParseSubscription(string(body))
	if err != nil {
		return 0, fmt.Errorf("failed to parse subscription: %w", err)
	}
	return len(proxies), nil
}

type providerFile struct {
	Type        string `yaml:"type"`
	URL         string `yaml:"url"`
	Path        string `yaml:"path"`
	Interval    int    `yaml:"interval"`
	HealthCheck struct {
		Enable   bool   `yaml:"enable"`
		URL      string `yaml:"url"`
		Interval int    `yaml:"interval"`
	} `yaml:"health-check"`
}

// buildProviderYAML marshals instead of string-formatting, so a URL
// containing newlines or YAML metacharacters cannot inject extra keys.
func buildProviderYAML(item Subscription) ([]byte, error) {
	pf := providerFile{
		Type:     "http",
		URL:      item.URL,
		Path:     "./proxy_providers/" + item.ProviderFilename,
		Interval: item.UpdateInterval,
	}
	pf.HealthCheck.Enable = true
	pf.HealthCheck.URL = "https://cp.cloudflare.com/generate_204"
	pf.HealthCheck.Interval = 600
	return yaml.Marshal(pf)
}

func (s *Service) writeProviderFile(item Subscription) error {
	if err := os.MkdirAll(s.providerDir, 0755); err != nil {
		return err
	}
	content, err := buildProviderYAML(item)
	if err != nil {
		return err
	}
	target, err := safepath.SafeJoin(s.providerDir, item.ProviderFilename)
	if err != nil {
		return err
	}
	if err := os.WriteFile(target, content, 0600); err != nil {
		return err
	}
	return os.Chmod(target, 0600)
}

func (s *Service) validate(item Subscription, existing []Subscription, selfID string) error {
	if item.Name == "" {
		return fmt.Errorf("name is required")
	}
	if item.URL == "" {
		return fmt.Errorf("url is required")
	}
	if _, err := s.fetchOptions().ValidateURL(item.URL); err != nil {
		return err
	}
	if item.ProviderFilename == "" || !strings.HasSuffix(item.ProviderFilename, ".yaml") && !strings.HasSuffix(item.ProviderFilename, ".yml") {
		return fmt.Errorf("provider filename must end with .yaml or .yml")
	}
	for _, existingItem := range existing {
		if existingItem.ID == selfID {
			continue
		}
		if strings.EqualFold(existingItem.Name, item.Name) {
			return fmt.Errorf("subscription name already exists")
		}
		if strings.EqualFold(existingItem.ProviderFilename, item.ProviderFilename) {
			return fmt.Errorf("provider filename already exists")
		}
	}
	return nil
}

func (s *Service) load() ([]Subscription, error) {
	if _, err := os.Stat(s.storePath); os.IsNotExist(err) {
		return []Subscription{}, nil
	}
	data, err := os.ReadFile(s.storePath)
	if err != nil {
		return nil, err
	}
	var items []Subscription
	if len(data) == 0 {
		return []Subscription{}, nil
	}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Service) save(items []Subscription) error {
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.storePath), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(s.storePath, data, 0600); err != nil {
		return err
	}
	return os.Chmod(s.storePath, 0600)
}

func (s *Service) findIndex(items []Subscription, id string) int {
	for idx, item := range items {
		if item.ID == id {
			return idx
		}
	}
	return -1
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = slugRe.ReplaceAllString(value, "-")
	value = strings.Trim(value, "-")
	if value == "" {
		return "subscription"
	}
	return value
}

func normalizeFilename(value string) string {
	value = strings.TrimSpace(filepath.Base(value))
	if value == "" {
		return ""
	}
	if !strings.HasSuffix(value, ".yaml") && !strings.HasSuffix(value, ".yml") {
		value += ".yaml"
	}
	return value
}

func normalizeInterval(value int) int {
	if value <= 0 {
		return 3600
	}
	return value
}

func (s *Service) StartScheduler(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	go func() {
		s.checkAndRefreshSubscriptions()

		for {
			select {
			case <-ticker.C:
				s.checkAndRefreshSubscriptions()
			case <-ctx.Done():
				ticker.Stop()
				return
			}
		}
	}()
}

func (s *Service) checkAndRefreshSubscriptions() {
	s.mu.Lock()
	items, err := s.load()
	s.mu.Unlock()

	if err != nil {
		return
	}

	for _, item := range items {
		if !item.Enabled || item.UpdateInterval <= 0 {
			continue
		}

		due := false
		if item.LastSuccessAt == "" {
			due = true
		} else {
			lastSuccess, err := time.Parse(time.RFC3339, item.LastSuccessAt)
			if err != nil {
				due = true
			} else {
				// Treat UpdateInterval as seconds (matching UI config)
				if time.Since(lastSuccess) >= time.Duration(item.UpdateInterval)*time.Second {
					due = true
				}
			}
		}

		if due {
			logger.Infof("Background scheduler: updating profile subscription %s (%s)", item.Name, item.ID)
			_, _ = s.Refresh(item.ID)
		}
	}
}
