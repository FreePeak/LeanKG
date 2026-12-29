// Package setupcfg is the Go port of the Rust first-run setup contract
// (src/setup_config.rs, FR-ZCP-13): `<project>/.leankg/config.json` is the
// persisted auto/manual choice
//
//	{"setup": "auto" | "manual", "embed": bool, "config_version": 2}
//
// `embed` gates the automatic embed (see EmbedOffBy). Releases before
// `config_version` wrote `"embed": false` on every `index` without being asked,
// so that value next to `setup` and without `config_version` is nobody's choice
// and is ignored.
//
// Read semantics (never panic / never error out the setup flow):
//
//   - missing file  -> Outcome Missing + the zero Config (NotConfigured: the
//     caller decides whether a prompt is possible);
//   - corrupt file  -> Outcome Corrupt + the zero Config (the caller warns).
//
// Mode resolution precedence (pure, unit-tested): `--auto`/`--manual` flag >
// `LEANKG_SETUP_MODE` env > stored config.json > interactive prompt (only when
// stdin AND stdout are TTYs) > manual default, so a script never blocks.
//
// Divergence (additive, no Rust equivalent): unknown JSON keys survive a
// rewrite. Rust's serde ignored them on read and dropped them on the next
// save; this port keeps the whole object so a `leankg setup --reset` or a
// re-answered prompt cannot silently delete a field another tool wrote.
package setupcfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/FreePeak/LeanKG/internal/leankghome"
	"github.com/FreePeak/LeanKG/internal/pathguard"
)

// ConfigName is the persisted file name under `<project>/.leankg`.
const ConfigName = "config.json"

// The settings that stop an index from running anything the indexed repository
// names, and from letting it choose the store. A process that takes pushes over
// the git webhook, or clones on its own (the serve setup), indexes content
// other people control.
const (
	// NoRepoExecEnv is the explicit switch.
	NoRepoExecEnv = "LEANKG_NO_REPO_EXEC"
	// WebhookSecretEnv turns the git webhook on (internal/webhook).
	WebhookSecretEnv = "LEANKG_WEBHOOK_SECRET"
	// ServeSetupEnv makes serve clone and index repositories after it binds.
	ServeSetupEnv = "LEANKG_SETUP"
	// TrustRepoEnv set to "1" gives a server that others can reach the trust
	// of a local run back. The settings above override it.
	TrustRepoEnv = "LEANKG_TRUST_REPO"
)

// RepoExecForbidden names the setting that forbids running executables the
// indexed repository names, or "" when none does.
func RepoExecForbidden() string {
	for _, name := range []string{NoRepoExecEnv, WebhookSecretEnv} {
		if os.Getenv(name) != "" {
			return name
		}
	}
	if v := os.Getenv(ServeSetupEnv); v != "" && v != "0" && !strings.EqualFold(v, "false") {
		return ServeSetupEnv
	}
	return ""
}

var ignoredStoreSettings, sharedProjects sync.Map

// MarkShared records that the project at dir is served next to other projects,
// so the files of its repository choose nothing outside it.
func MarkShared(dir string) { sharedProjects.Store(canonical(dir), true) }

func canonical(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return dir
}

// reach is how the running server is reached; see Serving.
type reach struct {
	exposed string
	gated   func() bool
}

var serving atomic.Pointer[reach]

// Serving records how a long-running server is reached, until stop is called.
// exposed says why others can reach it from the start, "" when only this machine
// can. gated reports whether it authenticates callers, which means others are
// meant to reach it; it is asked on every decision, because the gate can turn on
// while the server runs. gated is nil until the store that holds the accounts is
// open.
func Serving(exposed string, gated func() bool) (stop func()) {
	serving.Store(&reach{exposed: exposed, gated: gated})
	return func() { serving.Store(nil) }
}

// Distrust says why the files of the project at dir may not reach outside it,
// by naming an executable, a store or a link, or "" for a local run, where they
// are the user's own.
func Distrust(dir string) string {
	if why := distrustAtStart(dir); why != "" {
		return why
	}
	if r := serving.Load(); r != nil && r.gated != nil && os.Getenv(TrustRepoEnv) != "1" && r.gated() {
		return "the server requires authentication, so others can reach it"
	}
	return ""
}

// distrustAtStart is Distrust as far as it is known before a store is opened.
func distrustAtStart(dir string) string {
	if why := RepoExecForbidden(); why != "" {
		return why + " is set"
	}
	if _, shared := sharedProjects.Load(canonical(dir)); shared {
		return "the server serves several projects"
	}
	if r := serving.Load(); r != nil && os.Getenv(TrustRepoEnv) != "1" {
		return r.exposed
	}
	return ""
}

// OperatorTrusts reports whether TrustRepoEnv gives the repository at dir its
// say back: it does unless something that overrides it distrusts the repository.
func OperatorTrusts(dir string) bool {
	return os.Getenv(TrustRepoEnv) == "1" && distrustAtStart(dir) == ""
}

// ConfineRepoFile refuses a path of the project at dir that resolves outside it
// when the project's files are not trusted: a pushed symlink would carry a read
// or a write out of the checkout. A local run follows its user's own links.
func ConfineRepoFile(dir, path string) error {
	why := Distrust(dir)
	if why == "" || !pathguard.Escapes(path, dir) {
		return nil
	}
	return fmt.Errorf("refusing %q: it resolves outside the project %q (%s)", path, dir, why)
}

// ReadRepoFile reads a config file of the project at dir, under ConfineRepoFile.
func ReadRepoFile(dir, path string) ([]byte, error) {
	if err := ConfineRepoFile(dir, path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// IgnoreRepoStoreSetting reports whether a leankg.yaml setting of the project
// at dir that chooses the store is to be ignored: content other people control
// never chooses it. It logs once per project and key, and never the value.
//
// The auth gate does not count here: the accounts that turn it on live in the
// store this setting chooses, so judging it again would swap a gated server's
// store for one that gates nobody.
func IgnoreRepoStoreSetting(dir, key string) bool {
	why := distrustAtStart(dir)
	if why == "" {
		return false
	}
	if _, logged := ignoredStoreSettings.LoadOrStore(dir+"\x00"+key, true); !logged {
		log.Printf("config: %q: %s in leankg.yaml ignored: %s", dir, key, why)
	}
	return true
}

// SetupMode is the chosen first-run setup mode.
type SetupMode string

// The two modes. Auto indexes (and optionally embeds) in the background right
// after registration; manual prints the next commands and lets the user run
// indexing explicitly.
const (
	ModeAuto   SetupMode = "auto"
	ModeManual SetupMode = "manual"
)

// ParseMode parses an env/CLI value ("auto" | "manual", case-insensitive).
// Anything else — including the empty string — yields ok=false.
func ParseMode(raw string) (mode SetupMode, ok bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto":
		return ModeAuto, true
	case "manual":
		return ModeManual, true
	default:
		return "", false
	}
}

// ModeFromEnv parses LEANKG_SETUP_MODE: unset, empty, or unrecognized means
// "no env signal", exactly as Rust's `and_then(parse_env_value)` did.
func ModeFromEnv() (SetupMode, bool) {
	return ParseMode(os.Getenv("LEANKG_SETUP_MODE"))
}

// Source is the provenance of the resolved setup mode (surfaced in the
// registration summary).
type Source string

// The provenance values, in precedence order.
const (
	SourceFlag          Source = "flag"
	SourceEnv           Source = "env"
	SourceStored        Source = "stored"
	SourcePrompt        Source = "prompt"
	SourceManualDefault Source = "manual_default"
)

// Config is the persisted per-project setup contract. Setup == nil means
// NotConfigured (the next run re-asks); Embed is the user's choice about
// embedding after an index, nil when they made none. InventedEmbed marks a
// file whose `"embed": false` an earlier release wrote on its own; Embed is
// then nil and Save removes the key.
//
// Raw is the whole decoded JSON object, so a rewrite preserves keys this
// package does not model. It is nil only for a Config that never came from
// Load/Parse.
type Config struct {
	Setup         *SetupMode
	Embed         *bool
	InventedEmbed bool
	Raw           map[string]json.RawMessage
}

// versionKey marks a file written by a release that never invents `embed`.
const versionKey = "config_version"

// Outcome is the result of reading a setup config.
type Outcome int

const (
	// OutcomeFound: the file exists and parsed.
	OutcomeFound Outcome = iota
	// OutcomeMissing: no file at all (NotConfigured).
	OutcomeMissing
	// OutcomeCorrupt: the file exists but is not a valid setup config.
	OutcomeCorrupt
)

// PathFor returns the setup config path for a project root.
func PathFor(projectRoot string) string {
	return filepath.Join(projectRoot, ".leankg", ConfigName)
}

// rawConfig is the typed view of the known fields. Both pointers distinguish
// "absent/null" from a value, which is what decides NotConfigured and what
// lets a wrong-typed known field be reported as corrupt instead of silently
// defaulted.
type rawConfig struct {
	Setup *string `json:"setup"`
	Embed *bool   `json:"embed"`
}

// Parse decodes the config from raw JSON text. An unknown key is kept on
// Config.Raw; a wrong-typed known key (including an unknown `setup` mode
// string) is an error.
func Parse(raw []byte) (Config, error) {
	var typed rawConfig
	if err := json.Unmarshal(raw, &typed); err != nil {
		return Config{}, err
	}
	cfg := Config{}
	if typed.Setup != nil {
		mode, ok := ParseMode(*typed.Setup)
		if !ok {
			return Config{}, fmt.Errorf("unknown setup mode %q", *typed.Setup)
		}
		cfg.Setup = &mode
	}
	rawMap := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return Config{}, err
	}
	if !rawConfigIsObject(raw) {
		return Config{}, fmt.Errorf("setup config must be a JSON object")
	}
	cfg.Raw = rawMap
	_, versioned := rawMap[versionKey]
	cfg.InventedEmbed = typed.Embed != nil && !*typed.Embed && typed.Setup != nil && !versioned
	if !cfg.InventedEmbed {
		cfg.Embed = typed.Embed
	}
	return cfg, nil
}

// Load reads the setup config for projectRoot. Missing/corrupt degrade to the
// zero Config with the outcome reported — never an error.
func Load(projectRoot string) (Config, Outcome) {
	return loadFile(PathFor(projectRoot))
}

// HomePath is the per-user setup config, the fallback for every project.
func HomePath() string { return filepath.Join(leankghome.Dir(), ConfigName) }

// LoadHome is Load for HomePath.
func LoadHome() (Config, Outcome) { return loadFile(HomePath()) }

// EmbedOffBy returns the config file that turns the automatic embed off for
// projectRoot, or "" when embedding is on. The project's file decides over the
// home file; with no choice in either, embedding is on.
func EmbedOffBy(projectRoot string) string {
	for _, path := range []string{PathFor(projectRoot), HomePath()} {
		if cfg, _ := loadFile(path); cfg.Embed != nil {
			if *cfg.Embed {
				return ""
			}
			if abs, err := filepath.Abs(path); err == nil {
				return abs
			}
			return path
		}
	}
	return ""
}

func loadFile(path string) (Config, Outcome) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, OutcomeMissing
	}
	cfg, perr := Parse(raw)
	if perr != nil {
		return Config{}, OutcomeCorrupt
	}
	return cfg, OutcomeFound
}

// Save persists the config (creating `.leankg/` when missing). Every key the
// document already carried is written back; `setup` is omitted entirely when
// no choice is stored, matching the Rust `skip_serializing_if`. `embed` is
// written only when the user chose it.
func Save(projectRoot string, cfg Config) error {
	path := PathFor(projectRoot)
	if err := ConfineRepoFile(projectRoot, path); err != nil {
		return err
	}
	if parent := filepath.Dir(path); parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	out := map[string]json.RawMessage{}
	for k, v := range cfg.Raw {
		out[k] = v
	}
	// The typed fields are authoritative: Raw may predate this Config (a
	// caller that built one by hand carries no Raw at all), and a rewrite
	// must never lose the decision it was asked to store.
	delete(out, "embed")
	if cfg.Embed != nil {
		out["embed"] = json.RawMessage(strconv.FormatBool(*cfg.Embed))
	}
	out[versionKey] = json.RawMessage("2")
	if cfg.Setup != nil {
		encoded, merr := json.Marshal(string(*cfg.Setup))
		if merr != nil {
			return merr
		}
		out["setup"] = encoded
	} else {
		delete(out, "setup")
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, encoded, "", "  "); err != nil {
		return err
	}
	pretty.WriteByte('\n')
	return os.WriteFile(path, pretty.Bytes(), 0o644)
}

// ResetSetupChoice clears the stored setup choice so the next registration
// re-asks. Every other field (notably `embed`) is kept. Reports false when no
// config file exists yet.
func ResetSetupChoice(projectRoot string) (bool, error) {
	if _, err := os.Stat(PathFor(projectRoot)); err != nil {
		return false, nil
	}
	cfg, _ := Load(projectRoot)
	cfg.Setup = nil
	if err := Save(projectRoot, cfg); err != nil {
		return false, err
	}
	return true, nil
}

// Decision is a resolved setup mode plus where it came from.
type Decision struct {
	Mode   SetupMode
	Source Source
}

// ResolveMode resolves the setup mode with the Rust precedence: flag > env >
// stored > prompt (TTY-gated) > manual default. prompt is only consulted when
// interactive is true and no earlier signal resolved; a nil prompt is the
// same as a prompt that returned no answer.
func ResolveMode(flag, env, stored *SetupMode, interactive bool, prompt func() *SetupMode) Decision {
	if flag != nil {
		return Decision{Mode: *flag, Source: SourceFlag}
	}
	if env != nil {
		return Decision{Mode: *env, Source: SourceEnv}
	}
	if stored != nil {
		return Decision{Mode: *stored, Source: SourceStored}
	}
	if interactive && prompt != nil {
		if mode := prompt(); mode != nil {
			return Decision{Mode: *mode, Source: SourcePrompt}
		}
	}
	return Decision{Mode: ModeManual, Source: SourceManualDefault}
}

// Interactive reports whether the prompt may be used: stdin AND stdout are
// both terminals (Rust: `stdin.is_terminal() && stdout.is_terminal()`).
func Interactive() bool {
	return isTerminal(os.Stdin) && isTerminal(os.Stdout)
}

// rawConfigIsObject reports whether raw decodes to a JSON object (the only
// shape a setup config can have). Parse has already rejected a syntax error by
// the time this runs, so a false result means a JSON array/string/number.
func rawConfigIsObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}
