package bundle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/juice-shop/multi-juicer/internal/passcode"
	"golang.org/x/crypto/bcrypt"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Bundle holds all the dependencies and configuration that are used by the routes
// for testing it can be mocked out, see testutil/testUtils.go for helper functions to easily mock out the bundle
type Bundle struct {
	RuntimeEnvironment RuntimeEnvironment
	ClientSet          kubernetes.Interface
	// generates a random passcode. On the bundle to have a static passcode in tests for easier assertions
	GeneratePasscode func() string
	// returns the (cluster internal) url for a team used by the proxy to forward the request to. On the bundle to allow the tests to proxy requests to a local testing server
	GetJuiceShopUrlForTeam func(team string, bundle *Bundle) string
	BcryptRounds           int
	StaticAssetsDirectory  string `json:"staticAssetsDirectory"`
	Config                 *Config
	Log                    *slog.Logger

	// LongPollDefaultWaitTimeout amount of time that HTTP Long Polling Endpoints wait for new data to arrive before returning a empty no changes response
	LongPollDefaultWaitTimeout time.Duration

	JuiceShopChallenges []JuiceShopChallenge

	// Services - set after Bundle creation to avoid cyclic dependencies
	ScoringService      ScoringService
	NotificationService NotificationService
}

type RuntimeEnvironment struct {
	Namespace string `json:"namespace"`
}

type Config struct {
	JuiceShopConfig       JuiceShopConfig `json:"juiceShop"`
	MaxInstances          int             `json:"maxInstances"`
	TeamPasscodeLength    int             `json:"teamPasscodeLength"`
	CookieConfig          CookieConfig    `json:"cookie"`
	ThemeConfig           ThemeConfig     `json:"theme"`
	Views                 ViewsConfig     `json:"views"`
	WebhookConfig         WebhookConfig   `json:"webhook"`
	AdminConfig           *AdminConfig
	ContentSecurityPolicy string
	Cleanup               CleanupConfig
}

// ThemeConfig customizes the look of the MultiJuicer balancer UI itself
type ThemeConfig struct {
	// LogoURL overrides the MultiJuicer logo shown in the balancer UI.
	LogoURL string `json:"logoUrl"`
	// FaviconURL overrides the favicon used by the balancer UI.
	FaviconURL string `json:"faviconUrl"`
}

// ViewsConfig controls which optional pages of the MultiJuicer balancer UI are enabled.
// Each view has its own struct so that view specific options can be added later on.
type ViewsConfig struct {
	ScoreOverview ViewConfig              `json:"scoreOverview"`
	Ctf           ViewConfig              `json:"ctf"`
	ClassProgress ClassProgressViewConfig `json:"classProgress"`
}

type ViewConfig struct {
	Enabled bool `json:"enabled"`
}

type ClassProgressViewConfig struct {
	Enabled bool             `json:"enabled"`
	Groups  []ChallengeGroup `json:"groups"`
}

type ChallengeGroup struct {
	Name       string   `json:"name"`
	Challenges []string `json:"challenges"`
}

// DefaultViewsConfig returns the views config used for keys missing in the config file. All views except the class progress are enabled by default.
func DefaultViewsConfig() ViewsConfig {
	return ViewsConfig{
		ScoreOverview: ViewConfig{Enabled: true},
		Ctf:           ViewConfig{Enabled: true},
		ClassProgress: ClassProgressViewConfig{Groups: []ChallengeGroup{}},
	}
}

func validateClassProgressConfig(classProgress ClassProgressViewConfig, challenges []JuiceShopChallenge) error {
	if !classProgress.Enabled {
		return nil
	}
	if len(classProgress.Groups) == 0 {
		return errors.New("views.classProgress.groups must not be empty")
	}
	seenGroupNames := map[string]bool{}
	seenChallenges := map[string]bool{}
	for _, group := range classProgress.Groups {
		if group.Name == "" {
			return errors.New("views.classProgress.groups contains a group without a name")
		}
		if seenGroupNames[group.Name] {
			return fmt.Errorf("views.classProgress.groups contains the group name %q more than once", group.Name)
		}
		seenGroupNames[group.Name] = true
		if len(group.Challenges) == 0 {
			return fmt.Errorf("views.classProgress.groups group %q must contain at least one challenge", group.Name)
		}
		for _, key := range group.Challenges {
			if !slices.ContainsFunc(challenges, func(challenge JuiceShopChallenge) bool { return challenge.Key == key }) {
				return fmt.Errorf("views.classProgress.groups contains unknown challenge %q", key)
			}
			if seenChallenges[key] {
				return fmt.Errorf("views.classProgress.groups contains the challenge %q more than once", key)
			}
			seenChallenges[key] = true
		}
	}
	return nil
}

type CleanupConfig struct {
	// MaxInactive is the duration of inactivity after which a JuiceShop deployment is deleted.
	// When zero the cleanup loop is disabled.
	MaxInactive time.Duration
}

type AdminConfig struct {
	Password string `json:"password"`
}

type CookieConfig struct {
	// CookieSigningKey is used to create a hmac signature of the team name to have  readable but cryptographically secure cookie name to identify the team
	SigningKey string `json:"signingKey"`

	// CookieName is the name of the cookie that is used to store the team name
	Name string `json:"name"`

	// Secure controls if the Secure attribute is set on the cookie.
	Secure bool `json:"secure"`
}

// WebhookConfig holds settings for the cluster-internal solutions webhook.
// The SigningKey is used to HMAC-sign each team's webhook URL so that a
// compromised Juice Shop cannot forge solves for a different team.
type WebhookConfig struct {
	SigningKey string `json:"-"`
}

type LLMConfig struct {
	Enabled bool   `json:"enabled"`
	Model   string `json:"model"`
	ApiUrl  string `json:"apiUrl"`
	// ApiKey is sourced from the LLM_API_KEY env var, never the JSON config.
	ApiKey string `json:"-"`
}

type JuiceShopConfig struct {
	Image            string                        `json:"image"`
	Tag              string                        `json:"tag"`
	ImagePullPolicy  corev1.PullPolicy             `json:"imagePullPolicy"`
	ImagePullSecrets []corev1.LocalObjectReference `json:"imagePullSecrets"`
	CtfKey           string                        `json:"ctfKey"`
	NodeEnv          string                        `json:"nodeEnv"`

	PodSecurityContext       corev1.PodSecurityContext   `json:"podSecurityContext"`
	ContainerSecurityContext corev1.SecurityContext      `json:"containerSecurityContext"`
	Resources                corev1.ResourceRequirements `json:"resources"`
	Tolerations              []corev1.Toleration         `json:"tolerations"`
	Affinity                 corev1.Affinity             `json:"affinity"`
	Env                      []corev1.EnvVar             `json:"env"`
	EnvFrom                  []corev1.EnvFromSource      `json:"envFrom"`
	Volumes                  []corev1.Volume             `json:"volumes"`
	VolumeMounts             []corev1.VolumeMount        `json:"volumeMounts"`
	RuntimeClassName         *string                     `json:"runtimeClassName"`

	LLM LLMConfig `json:"llm"`

	JuiceShopPodConfig JuiceShopPodConfig `json:"pod"`
}

type JuiceShopPodConfig struct {
	Annotations map[string]string `json:"annotations"`
	Labels      map[string]string `json:"labels"`
}

// JuiceShopChallenge represents a challenge in the Juice Shop that can be solved by the participants
type JuiceShopChallenge struct {
	Name          string   `json:"name"`
	Category      string   `json:"category"`
	Tags          []string `json:"tags"`
	Description   string   `json:"description"`
	Difficulty    int      `json:"difficulty"`
	Hint          string   `json:"hint"`
	HintUrl       string   `json:"hintUrl"`
	MitigationUrl string   `json:"mitigationUrl"`
	Key           string   `json:"key"`
	DisabledEnv   []string `json:"disabledEnv"`
}

// TeamScore represents a team's current score and challenge progress
type TeamScore struct {
	Name              string              `json:"name"`
	Score             int                 `json:"score"`
	Position          int                 `json:"position"`
	Challenges        []ChallengeProgress `json:"challenges"`
	LastUpdate        time.Time           `json:"lastUpdate"`
	InstanceReadiness bool                `json:"readiness"`
}

func (t *TeamScore) EqualsIgnoringLastUpdate(other *TeamScore) bool {
	if t.Name != other.Name {
		return false
	}
	if t.Score != other.Score {
		return false
	}
	if t.Position != other.Position {
		return false
	}
	if len(t.Challenges) != len(other.Challenges) {
		return false
	}
	for i := range t.Challenges {
		if t.Challenges[i].Key != other.Challenges[i].Key {
			return false
		}
	}
	return t.InstanceReadiness == other.InstanceReadiness
}

// ChallengeProgress represents a solved challenge
type ChallengeProgress struct {
	Key      string    `json:"key"`
	SolvedAt time.Time `json:"solvedAt"`
}

// Notification represents a system-wide notification
type Notification struct {
	Message   string     `json:"message"`
	Enabled   bool       `json:"enabled"`
	UpdatedAt time.Time  `json:"updatedAt"`
	EndDate   *time.Time `json:"endDate,omitempty"`
	// FreezeScoreboardOnEnd, when true, freezes the scoreboard once the countdown
	// (EndDate) has elapsed: challenge solves reported by JuiceShops after the
	// end date are ignored so the final scores stay locked in.
	FreezeScoreboardOnEnd bool `json:"freezeScoreboardOnEnd"`
}

// ScoringService defines the interface for the scoring service
type ScoringService interface {
	GetScores() map[string]*TeamScore
	GetScoreForTeam(team string) (*TeamScore, bool)
	// GetInstanceReadiness reports whether the team's JuiceShop instance is ready to
	// serve traffic. known is false for teams the deployment watcher hasn't seen.
	GetInstanceReadiness(team string) (ready bool, known bool)
	GetTopScores() []*TeamScore
	GetTopScoresWithTimestamp() ([]*TeamScore, time.Time)
	WaitForUpdatesNewerThan(ctx context.Context, lastSeenUpdate time.Time) []*TeamScore
	WaitForUpdatesNewerThanWithTimestamp(ctx context.Context, lastSeenUpdate time.Time) ([]*TeamScore, time.Time)
	WaitForTeamUpdatesNewerThan(ctx context.Context, team string, lastSeenUpdate time.Time) *TeamScore
	CalculateAndCacheScoreBoard(ctx context.Context) error
	StartingScoringWorker(ctx context.Context)
}

// NotificationService defines the interface for the notification service
type NotificationService interface {
	GetNotificationWithTimestamp() (*Notification, time.Time)
	WaitForUpdatesNewerThan(ctx context.Context, lastSeenUpdate time.Time) (*Notification, time.Time, bool)
	StartNotificationWatcher(ctx context.Context)
	SetNotification(ctx context.Context, message string, enabled bool) error
	SetEndDate(ctx context.Context, endDate *time.Time, freezeScoreboardOnEnd bool) error
	// IsScoreboardFrozen reports whether the scoreboard is currently frozen,
	// i.e. freezing is enabled and the configured end date has already passed.
	IsScoreboardFrozen() bool
}

// ParseLogLevel converts a log level string to a slog.Level.
// Valid values: "debug", "info", "warn"/"warning", "error". Defaults to info.
func ParseLogLevel(level string) slog.Level {
	switch strings.ToLower(level) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func getJuiceShopUrlForTeam(team string, bundle *Bundle) string {
	return fmt.Sprintf("http://juiceshop-%s.%s.svc.cluster.local:3000", team, bundle.RuntimeEnvironment.Namespace)
}

func New() *Bundle {
	kubeClientConfig, err := rest.InClusterConfig()
	if err != nil {
		panic(err.Error())
	}
	clientset, err := kubernetes.NewForConfig(kubeClientConfig)
	if err != nil {
		panic(err.Error())
	}

	namespace := os.Getenv("NAMESPACE")
	if namespace == "" {
		panic(errors.New("environment variable 'NAMESPACE' must be set"))
	}

	cookieSigningKey := os.Getenv("MULTI_JUICER_CONFIG_COOKIE_SIGNING_KEY")
	if cookieSigningKey == "" {
		panic(errors.New("environment variable 'MULTI_JUICER_CONFIG_COOKIE_SIGNING_KEY' must be set"))
	}

	webhookSigningKey := os.Getenv("MULTI_JUICER_CONFIG_WEBHOOK_SIGNING_KEY")
	if webhookSigningKey == "" {
		panic(errors.New("environment variable 'MULTI_JUICER_CONFIG_WEBHOOK_SIGNING_KEY' must be set"))
	}

	adminPasswordKey := os.Getenv("MULTI_JUICER_CONFIG_ADMIN_PASSWORD")
	if adminPasswordKey == "" {
		panic(errors.New("environment variable 'MULTI_JUICER_CONFIG_ADMIN_PASSWORD' must be set"))
	}

	config, err := readConfigFromFile("/config/config.json")
	if err != nil {
		panic(err)
	}

	switch {
	case config.TeamPasscodeLength == 0:
		config.TeamPasscodeLength = 12
	case config.TeamPasscodeLength < 8:
		panic(errors.New("teamPasscodeLength must be at least 8"))
	case config.TeamPasscodeLength%4 != 0:
		panic(errors.New("teamPasscodeLength must be a multiple of 4. e.g. 8, 12, 16"))
	}

	config.CookieConfig.SigningKey = cookieSigningKey
	config.WebhookConfig.SigningKey = webhookSigningKey
	config.AdminConfig = &AdminConfig{Password: adminPasswordKey}
	config.ContentSecurityPolicy = os.Getenv("MULTI_JUICER_CONTENT_SECURITY_POLICY")

	if config.JuiceShopConfig.LLM.Enabled {
		llmAPIKey := os.Getenv("LLM_API_KEY")
		if llmAPIKey == "" {
			panic(errors.New("environment variable 'LLM_API_KEY' must be set when juiceShop.llm.enabled is true"))
		}
		llmAPIURL := os.Getenv("LLM_API_URL")
		if llmAPIURL == "" {
			panic(errors.New("environment variable 'LLM_API_URL' must be set when juiceShop.llm.enabled is true"))
		}
		config.JuiceShopConfig.LLM.ApiKey = llmAPIKey
		config.JuiceShopConfig.LLM.ApiUrl = llmAPIURL
	}

	if maxInactiveString := os.Getenv("MAX_INACTIVE_DURATION"); maxInactiveString != "" {
		maxInactive, err := time.ParseDuration(maxInactiveString)
		if err != nil {
			panic(fmt.Errorf("could not parse MAX_INACTIVE_DURATION %q: %w", maxInactiveString, err))
		}
		config.Cleanup.MaxInactive = maxInactive
	}

	// read /challenges.json file
	challengesBytes, err := os.ReadFile("/challenges.json")
	if err != nil {
		panic(err)
	}

	var challenges []JuiceShopChallenge
	err = json.Unmarshal(challengesBytes, &challenges)
	if err != nil {
		panic(err)
	}

	if err := validateClassProgressConfig(config.Views.ClassProgress, challenges); err != nil {
		panic(err)
	}

	return &Bundle{
		ClientSet:             clientset,
		StaticAssetsDirectory: "/public/",
		RuntimeEnvironment: RuntimeEnvironment{
			Namespace: namespace,
		},
		GeneratePasscode:           passcode.GetPasscodeGeneratorWithPasscodeLength(config.TeamPasscodeLength),
		GetJuiceShopUrlForTeam:     getJuiceShopUrlForTeam,
		BcryptRounds:               bcrypt.DefaultCost,
		Log:                        slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: ParseLogLevel(os.Getenv("LOG_LEVEL"))})),
		LongPollDefaultWaitTimeout: 25 * time.Second,
		Config:                     config,
		JuiceShopChallenges:        challenges,
	}
}

func readConfigFromFile(filePath string) (*Config, error) {
	// pre-populate defaults, the decoder only overwrites the keys present in the file
	config := Config{Views: DefaultViewsConfig()}

	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open config file: %w", err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("failed to decode config file: %w", err)
	}

	return &config, err
}
