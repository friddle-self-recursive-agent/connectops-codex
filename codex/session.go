package codex

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// SessionRequest contains task input. Deployment configuration supplies the image and authentication.
type SessionRequest struct {
	Prompt string `json:"prompt"`
	Model  string `json:"model,omitempty"`
}

type SessionResult struct {
	SessionID          string        `json:"sessionId"`
	Status             string        `json:"status"`
	Summary            string        `json:"summary,omitempty"`
	Decision           string        `json:"decision,omitempty"`
	SuccessfulCommands int           `json:"successfulCommands"`
	Steps              []SessionStep `json:"steps,omitempty"`
	StepsOmitted       int           `json:"stepsOmitted,omitempty"`
}

type SessionStep struct {
	Type     string `json:"type"`
	ExitCode *int   `json:"exitCode,omitempty"`
}

type SessionRuntime struct {
	Image           string          `json:"image"`
	Auth            json.RawMessage `json:"auth"`
	CredentialFiles ToolFiles       `json:"credentialFiles"`
	Proxy           string          `json:"proxy,omitempty"`
	// Docker is a trusted installation-time command and defaults to docker.
	Docker string `json:"-"`
	// A local operator may attach an isolated, credential-free source export.
	// JSON from a caller must never select a host mount.
	ExportDir string `json:"-"`
}

type ToolFiles struct {
	Kubeconfig     string `json:"kubeconfig,omitempty"`
	GitCredentials string `json:"gitCredentials,omitempty"`
}

var decisionMarker = regexp.MustCompile(`(?m)^\[decision:([A-Za-z0-9_-]+)\]\s*$`)

//go:embed session_entry.mjs
var sessionEntry []byte

// Run uses a fresh container root filesystem for this session and restores auth.json inside it.
func (runtime SessionRuntime) Run(ctx context.Context, req SessionRequest, readonly bool) (SessionResult, error) {
	if runtime.Image == "" || strings.ContainsAny(runtime.Image, " \t\n") || strings.HasPrefix(runtime.Image, "-") {
		return SessionResult{}, errors.New("Codex chroot image is not configured")
	}
	if strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > 512<<10 {
		return SessionResult{}, errors.New("Codex prompt is empty or too large")
	}
	if os.Getuid() == 0 {
		return SessionResult{}, errors.New("Codex ConnectorOps requires a non-root host user")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	root, err := os.MkdirTemp("", "codex-session-")
	if err != nil {
		return SessionResult{}, err
	}
	defer os.RemoveAll(root)
	home := filepath.Join(root, "home")
	authDir := filepath.Join(home, ".codex")
	workspace := filepath.Join(root, "workspace")
	for _, dir := range []string{home, authDir, workspace} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return SessionResult{}, err
		}
	}
	if len(runtime.Auth) > 256<<10 || !json.Valid(runtime.Auth) {
		return SessionResult{}, errors.New("Codex Provider auth secret is missing or malformed")
	}
	authPath := filepath.Join(authDir, "auth.json")
	if err := os.WriteFile(authPath, runtime.Auth, 0o600); err != nil {
		return SessionResult{}, err
	}
	if AuthStatus(authPath) != "present" {
		return SessionResult{}, errors.New("Codex Provider auth secret has an unsupported file shape")
	}
	if err := restoreToolFiles(home, runtime.CredentialFiles); err != nil {
		return SessionResult{}, err
	}

	docker := runtime.Docker
	if docker == "" {
		docker = "docker"
	}
	name := filepath.Base(root)
	settings := "cli_auth_credentials_store = \"file\"\n"
	entrypoint, entryArgs := "codex", []string{}
	var proxy *sessionProxy
	var proxyMounts []string
	if runtime.Proxy != "" {
		proxy, err = startSessionProxy(filepath.Join(authDir, "model.sock"), runtime.Proxy, runtime.Auth)
		if err != nil {
			return SessionResult{}, err
		}
		defer proxy.close()
		settings += proxy.settings
		proxyDir := filepath.Join(root, "proxy")
		if err := writeProxyTLS(proxyDir); err != nil {
			return SessionResult{}, err
		}
		proxyMounts = []string{
			"--mount", "type=bind,source=" + proxyDir + ",target=/codex-proxy,readonly",
			"--mount", "type=bind,source=" + filepath.Join(proxyDir, "trust.pem") + ",target=/etc/ssl/certs/ca-certificates.crt,readonly",
		}
		if err := os.WriteFile(filepath.Join(authDir, "session-entry.mjs"), sessionEntry, 0o600); err != nil {
			return SessionResult{}, err
		}
		entrypoint, entryArgs = "node", []string{"/home/node/.codex/session-entry.mjs"}
	}
	if err := os.WriteFile(filepath.Join(authDir, "config.toml"), []byte(settings), 0o600); err != nil {
		return SessionResult{}, err
	}
	if runtime.ExportDir != "" {
		resolved, err := filepath.EvalSymlinks(runtime.ExportDir)
		if err != nil || !filepath.IsAbs(resolved) || resolved == "/" || strings.ContainsAny(resolved, ",\n\r") || readonly {
			return SessionResult{}, errors.New("invalid source export")
		}
		info, err := os.Stat(resolved)
		if err != nil || !info.IsDir() {
			return SessionResult{}, errors.New("source export is not a directory")
		}
		if _, err := os.Lstat(filepath.Join(resolved, ".git")); !os.IsNotExist(err) {
			return SessionResult{}, errors.New("use a clean export without git credentials")
		}
		workspace = resolved
	}
	workspaceMount := "type=bind,source=" + workspace + ",target=/workspace"
	if readonly {
		workspaceMount += ",readonly"
	}
	args := []string{"run", "--rm", "--name", name, "--pull=never", "--interactive",
		"--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user", "node", "--network", "bridge", "--pids-limit", "256", "--tmpfs", "/tmp:rw,nosuid,nodev,mode=1777",
		"--mount", "type=bind,source=" + home + ",target=/home/node",
		"--mount", workspaceMount,
		"--workdir", "/workspace"}
	args = append(args, proxyMounts...)
	args = append(args, "--entrypoint", entrypoint, runtime.Image)
	args = append(args, entryArgs...)
	args = append(args, "-a", "never", "exec", "--json", "--skip-git-repo-check")
	// The unprivileged container supplies the filesystem sandbox. A second user
	// namespace is unavailable on hosts that filter nested namespace creation.
	args = append(args, "--sandbox", "danger-full-access")
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	args = append(args, "-")
	cmd := exec.CommandContext(ctx, docker, args...)
	cmd.Stdin = strings.NewReader(req.Prompt)
	cmd.Stderr = io.Discard
	out, err := cmd.StdoutPipe()
	if err != nil {
		return SessionResult{}, err
	}
	if err := cmd.Start(); err != nil {
		return SessionResult{}, fmt.Errorf("启动 Codex chroot: %w", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		cmd := exec.CommandContext(cleanup, docker, "rm", "-f", name)
		_ = cmd.Run()
	}()
	result, readErr := readSession(out)
	if readErr != nil {
		if failure := proxyFailure(proxy); failure != "" {
			readErr = fmt.Errorf("%w (%s)", readErr, failure)
		}
	}
	if err := cmd.Wait(); err != nil {
		if result.SessionID != "" {
			result.Status = "failed"
			if readErr != nil {
				result.Summary = readErr.Error()
			} else {
				result.Summary = "Codex chroot exited with an error"
			}
			return result, nil
		}
		if ctx.Err() != nil {
			return SessionResult{}, ctx.Err()
		}
		if readErr != nil {
			return SessionResult{}, fmt.Errorf("Codex chroot 执行失败: %w", readErr)
		}
		return SessionResult{}, fmt.Errorf("Codex chroot 执行失败: %w", err)
	}
	if readErr != nil && result.SessionID != "" {
		result.Status = "failed"
		result.Summary = readErr.Error()
		return result, nil
	}
	return result, readErr
}

func restoreToolFiles(home string, files ToolFiles) error {
	if len(files.Kubeconfig)+len(files.GitCredentials) > 256<<10 {
		return errors.New("Codex Provider tool credentials are invalid")
	}
	if files.Kubeconfig != "" {
		dir := filepath.Join(home, ".kube")
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "config"), []byte(files.Kubeconfig), 0o600); err != nil {
			return err
		}
	}
	if files.GitCredentials != "" {
		if err := os.WriteFile(filepath.Join(home, ".git-credentials"), []byte(files.GitCredentials), 0o600); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[credential]\n\thelper = store\n"), 0o600)
	}
	return nil
}

func readSession(out io.Reader) (SessionResult, error) {
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 64<<10), 2<<20)
	var result SessionResult
	failure := ""
	for scan.Scan() {
		var event struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
			Message  string `json:"message"`
			Error    struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Message  string `json:"message"`
				ExitCode *int   `json:"exit_code"`
			} `json:"item"`
		}
		if json.Unmarshal(scan.Bytes(), &event) != nil {
			continue
		}
		switch event.Type {
		case "thread.started":
			result.SessionID = event.ThreadID
		case "turn.completed":
			result.Status = "completed"
		case "item.completed":
			switch event.Item.Type {
			case "command_execution", "agent_message", "file_change", "mcp_tool_call", "web_search", "error":
				// Keep the execution timeline without tool arguments, stdout or reasoning.
				if len(result.Steps) < 64 {
					result.Steps = append(result.Steps, SessionStep{Type: event.Item.Type, ExitCode: event.Item.ExitCode})
				} else {
					result.StepsOmitted++
				}
			}
			if event.Item.Type == "agent_message" {
				summary := []rune(event.Item.Text)
				result.Summary = string(summary[:min(1024, len(summary))])
				if match := decisionMarker.FindStringSubmatch(event.Item.Text); len(match) == 2 {
					result.Decision = match[1]
				}
			}
			if event.Item.Type == "error" {
				failure = classifySessionFailure(event.Item.Message, failure)
			}
			if event.Item.Type == "command_execution" && event.Item.ExitCode != nil && *event.Item.ExitCode == 0 {
				result.SuccessfulCommands++
			}
		case "error", "turn.failed":
			failure = classifySessionFailure(event.Message+" "+event.Error.Message, failure)
		}
	}
	if err := scan.Err(); err != nil {
		return SessionResult{}, err
	}
	if result.SessionID == "" || result.Status != "completed" {
		if failure != "" {
			return result, errors.New(failure)
		}
		return result, errors.New("Codex did not return a completed session")
	}
	return result, nil
}

func classifySessionFailure(message, previous string) string {
	message = strings.ToLower(message)
	switch {
	case strings.Contains(message, "must use an https origin"):
		return "Codex requires a trusted HTTPS model endpoint"
	case strings.Contains(message, "timed out"), strings.Contains(message, "timeout"):
		return "Codex model connection timed out"
	case strings.Contains(message, "unauthorized"), strings.Contains(message, "token_expired"):
		return "Codex model authorization was rejected"
	case strings.Contains(message, "connection refused"), strings.Contains(message, "connection reset"):
		return "Codex model connection could not be established"
	case strings.Contains(message, "bwrap"), strings.Contains(message, "namespace"):
		return "Codex tool sandbox could not start"
	default:
		return previous
	}
}
