package mcp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sipeed/picoclaw/pkg/config"
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/logger"
)

var (
	// ErrManagerClosed is returned when calls are attempted after Close started.
	ErrManagerClosed = errors.New("manager is closed")
	// ErrCloseTimeout is returned when Close cannot drain in-flight tool calls
	// before its wait deadline.
	ErrCloseTimeout = errors.New("mcp manager close timed out")
)

const defaultCloseWaitTimeout = 2 * time.Second

// headerTransport is an http.RoundTripper that adds custom headers only to the
// credential's initial origin. Redirects or external requests to another
// origin never receive the configured headers.
type headerTransport struct {
	base          http.RoundTripper
	headers       map[string]string
	initialOrigin string
	originMu      sync.Mutex
}

func requestURLOrigin(u *url.URL) string {
	if u == nil {
		return ""
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if scheme == "" || host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	if port == "" {
		return scheme + "://" + host
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

func originFromURLString(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return requestURLOrigin(parsed)
}

func sameOriginRedirectPolicy(initialURL string) func(*http.Request, []*http.Request) error {
	origin := originFromURLString(initialURL)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		if origin == "" || requestURLOrigin(req.URL) != origin {
			return fmt.Errorf("mcp redirect refused: cross-origin redirect from %s to %s",
				origin, requestURLOrigin(req.URL))
		}
		return nil
	}
}

func (t *headerTransport) origin(req *http.Request) string {
	t.originMu.Lock()
	defer t.originMu.Unlock()
	if t.initialOrigin == "" && req != nil {
		t.initialOrigin = requestURLOrigin(req.URL)
	}
	return t.initialOrigin
}

func expandHomeCommandPath(command string) string {
	if command == "" || command[0] != '~' {
		return command
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return command
	}
	if command == "~" {
		return home
	}
	if strings.HasPrefix(command, "~/") || strings.HasPrefix(command, "~\\") {
		return filepath.Join(home, command[2:])
	}
	return command
}

func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone the request to avoid modifying the original
	req = req.Clone(req.Context())

	// Add custom headers only to the initial target origin.
	origin := t.origin(req)
	if origin != "" && requestURLOrigin(req.URL) == origin {
		for key, value := range t.headers {
			req.Header.Set(key, value)
		}
	} else {
		for key := range t.headers {
			req.Header.Del(key)
		}
	}

	// Use the base transport
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// loadEnvFile loads environment variables from a file in .env format
// Each line should be in the format: KEY=value
// Lines starting with # are comments
// Empty lines are ignored
func loadEnvFile(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open env file: %w", err)
	}
	defer file.Close()

	envVars := make(map[string]string)
	scanner := bufio.NewScanner(file)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Parse KEY=value
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid format at line %d: %s", lineNum, line)
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		if key == "" {
			return nil, fmt.Errorf("invalid format at line %d: empty key", lineNum)
		}

		// Remove surrounding quotes if present
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') ||
				(value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}

		envVars[key] = value
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading env file: %w", err)
	}

	return envVars, nil
}

// ServerConnection represents a connection to an MCP server
type ServerConnection struct {
	Name        string
	Config      config.MCPServerConfig
	Client      *mcp.Client
	Session     *mcp.ClientSession
	Tools       []*mcp.Tool
	reconnectMu sync.Mutex
}

// Manager manages multiple MCP server connections
type Manager struct {
	servers          map[string]*ServerConnection
	runtimeEvents    runtimeevents.Bus
	onToolsChanged   func(serverName string, tools []*mcp.Tool)
	baseCtx          context.Context
	baseCancel       context.CancelFunc
	mu               sync.RWMutex
	closed           atomic.Bool    // changed from bool to atomic.Bool to avoid TOCTOU race
	wg               sync.WaitGroup // tracks in-flight CallTool calls
	inflightMu       sync.Mutex
	inflight         int
	idleCh           chan struct{} // closed when inflight returns to zero
	closeWaitTimeout time.Duration // optional override for Close wait limit
}

var connectServerFunc = connectServer

// ManagerOption configures an MCP manager.
type ManagerOption func(*Manager)

// WithRuntimeEvents injects the runtime event bus used for MCP observations.
func WithRuntimeEvents(eventBus runtimeevents.Bus) ManagerOption {
	return func(m *Manager) {
		m.runtimeEvents = eventBus
	}
}

// WithToolsChangedHandler registers a callback invoked whenever an MCP server
// sends notifications/tools/list_changed and its tool list is refreshed.
func WithToolsChangedHandler(fn func(serverName string, tools []*mcp.Tool)) ManagerOption {
	return func(m *Manager) {
		m.onToolsChanged = fn
	}
}

// SetToolsChangedHandler updates the callback invoked when an MCP server's
// tool list changes dynamically.
func (m *Manager) SetToolsChangedHandler(fn func(serverName string, tools []*mcp.Tool)) {
	m.mu.Lock()
	m.onToolsChanged = fn
	m.mu.Unlock()
}

// ServerEventPayload describes MCP server connection events.
type ServerEventPayload struct {
	Server    string `json:"server"`
	Type      string `json:"type,omitempty"`
	URL       string `json:"url,omitempty"`
	Command   string `json:"command,omitempty"`
	Tool      string `json:"tool,omitempty"`
	ToolCount int    `json:"tool_count,omitempty"`
	Error     string `json:"error,omitempty"`
}

// NewManager creates a new MCP manager
func NewManager(opts ...ManagerOption) *Manager {
	baseCtx, baseCancel := context.WithCancel(context.Background())
	m := &Manager{
		servers:    make(map[string]*ServerConnection),
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

func (m *Manager) ensureBaseContext() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.baseCtx == nil {
		m.baseCtx, m.baseCancel = context.WithCancel(context.Background())
	}
	return m.baseCtx
}

// LoadFromConfig loads MCP servers from configuration
func (m *Manager) LoadFromConfig(ctx context.Context, cfg *config.Config) error {
	return m.LoadFromMCPConfig(ctx, cfg.Tools.MCP, cfg.WorkspacePath())
}

// LoadFromMCPConfig loads MCP servers from MCP configuration and workspace path.
// This is the minimal dependency version that doesn't require the full Config object.
func (m *Manager) LoadFromMCPConfig(
	ctx context.Context,
	mcpCfg config.MCPConfig,
	workspacePath string,
) error {
	if !mcpCfg.Enabled {
		logger.InfoCF("mcp", "MCP integration is disabled", nil)
		return nil
	}

	if len(mcpCfg.Servers) == 0 {
		logger.InfoCF("mcp", "No MCP servers configured", nil)
		return nil
	}

	logger.InfoCF("mcp", "Initializing MCP servers",
		map[string]any{
			"count": len(mcpCfg.Servers),
		})

	var wg sync.WaitGroup
	errs := make(chan error, len(mcpCfg.Servers))
	enabledCount := 0

	for name, serverCfg := range mcpCfg.Servers {
		if !serverCfg.Enabled {
			logger.DebugCF("mcp", "Skipping disabled server",
				map[string]any{
					"server": name,
				})
			continue
		}

		enabledCount++
		wg.Add(1)
		go func(name string, serverCfg config.MCPServerConfig, workspace string) {
			defer wg.Done()

			// Resolve relative envFile paths relative to workspace
			if serverCfg.EnvFile != "" && !filepath.IsAbs(serverCfg.EnvFile) {
				if workspace == "" {
					err := fmt.Errorf(
						"workspace path is empty while resolving relative envFile %q for server %s",
						serverCfg.EnvFile,
						name,
					)
					logger.ErrorCF("mcp", "Invalid MCP server configuration",
						map[string]any{
							"server":   name,
							"env_file": serverCfg.EnvFile,
							"error":    err.Error(),
						})
					errs <- err
					return
				}
				serverCfg.EnvFile = filepath.Join(workspace, serverCfg.EnvFile)
			}

			if err := m.ConnectServer(ctx, name, serverCfg); err != nil {
				logger.ErrorCF("mcp", "Failed to connect to MCP server",
					map[string]any{
						"server": name,
						"error":  err.Error(),
					})
				errs <- fmt.Errorf("failed to connect to server %s: %w", name, err)
			}
		}(name, serverCfg, workspacePath)
	}

	wg.Wait()
	close(errs)

	// Collect errors
	var allErrors []error
	for err := range errs {
		allErrors = append(allErrors, err)
	}

	connectedCount := len(m.GetServers())

	// If all enabled servers failed to connect, return aggregated error
	if enabledCount > 0 && connectedCount == 0 {
		logger.ErrorCF("mcp", "All MCP servers failed to connect",
			map[string]any{
				"failed": len(allErrors),
				"total":  enabledCount,
			})
		return errors.Join(allErrors...)
	}

	if len(allErrors) > 0 {
		logger.WarnCF("mcp", "Some MCP servers failed to connect",
			map[string]any{
				"failed":    len(allErrors),
				"connected": connectedCount,
				"total":     enabledCount,
			})
		// Don't fail completely if some servers successfully connected
	}

	logger.InfoCF("mcp", "MCP server initialization complete",
		map[string]any{
			"connected": connectedCount,
			"total":     enabledCount,
		})

	return nil
}

// ConnectServer connects to a single MCP server
func (m *Manager) ConnectServer(
	ctx context.Context,
	name string,
	cfg config.MCPServerConfig,
) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	m.publishServerEvent(runtimeevents.KindMCPServerConnecting, name, cfg, 0, nil)
	connCtx := m.ensureBaseContext()
	conn, err := m.connectWithHook(connCtx, name, cfg)
	if err != nil {
		m.publishServerEvent(runtimeevents.KindMCPServerFailed, name, cfg, 0, err)
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed.Load() {
		_ = conn.Session.Close()
		m.publishServerEvent(runtimeevents.KindMCPServerFailed, name, cfg, 0, ErrManagerClosed)
		return ErrManagerClosed
	}

	m.servers[name] = conn
	for _, tool := range conn.Tools {
		toolName := ""
		if tool != nil {
			toolName = tool.Name
		}
		m.publishToolDiscovered(name, cfg, toolName)
	}
	m.publishServerEvent(runtimeevents.KindMCPServerConnected, name, cfg, len(conn.Tools), nil)
	return nil
}

func (m *Manager) connectWithHook(
	ctx context.Context,
	name string,
	cfg config.MCPServerConfig,
) (*ServerConnection, error) {
	if reflect.ValueOf(connectServerFunc).Pointer() != reflect.ValueOf(connectServer).Pointer() {
		return connectServerFunc(ctx, name, cfg)
	}
	return connectServerWithNotify(ctx, name, cfg, m.makeToolListChangedHandler(name))
}

func (m *Manager) makeToolListChangedHandler(serverName string) func(context.Context, *mcp.ToolListChangedRequest) {
	return func(_ context.Context, _ *mcp.ToolListChangedRequest) {
		if m.closed.Load() {
			return
		}
		go m.RefreshServerTools(serverName)
	}
}

// RefreshServerTools re-queries the tool list from one connected MCP server
// and notifies any registered tools-changed handler.
func (m *Manager) RefreshServerTools(serverName string) {
	if m.closed.Load() {
		return
	}
	m.mu.RLock()
	conn, ok := m.servers[serverName]
	baseCtx := m.baseCtx
	m.mu.RUnlock()
	if !ok || conn == nil || conn.Session == nil {
		return
	}
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	refreshCtx, cancel := context.WithTimeout(baseCtx, 30*time.Second)
	defer cancel()

	initResult := conn.Session.InitializeResult()
	tools, err := listServerTools(refreshCtx, serverName, conn.Session, initResult)
	if err != nil {
		logger.WarnCF("mcp", "Failed to refresh MCP server tools", map[string]any{
			"server": serverName,
			"error":  err.Error(),
		})
		return
	}

	m.mu.Lock()
	if m.closed.Load() {
		m.mu.Unlock()
		return
	}
	current, stillPresent := m.servers[serverName]
	if !stillPresent || current != conn {
		m.mu.Unlock()
		return
	}
	current.Tools = tools
	handler := m.onToolsChanged
	copied := make([]*mcp.Tool, len(tools))
	copy(copied, tools)
	m.mu.Unlock()

	if handler != nil {
		handler(serverName, copied)
	}
}

func connectServer(
	ctx context.Context,
	name string,
	cfg config.MCPServerConfig,
) (*ServerConnection, error) {
	return connectServerWithNotify(ctx, name, cfg, nil)
}

func connectServerWithNotify(
	ctx context.Context,
	name string,
	cfg config.MCPServerConfig,
	onToolListChanged func(context.Context, *mcp.ToolListChangedRequest),
) (*ServerConnection, error) {
	logger.InfoCF("mcp", "Connecting to MCP server",
		map[string]any{
			"server":     name,
			"command":    cfg.Command,
			"args_count": len(cfg.Args),
		})

	// Create client
	var clientOpts *mcp.ClientOptions
	if onToolListChanged != nil {
		clientOpts = &mcp.ClientOptions{
			ToolListChangedHandler: onToolListChanged,
		}
	}
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "picoclaw",
		Version: "1.0.0",
	}, clientOpts)

	// Create transport based on configuration
	// Auto-detect transport type if not explicitly specified
	var transport mcp.Transport
	transportType := config.EffectiveMCPTransportType(cfg)
	if transportType == "" {
		return nil, fmt.Errorf("either URL or command must be provided")
	}

	switch transportType {
	case "sse", "http":
		if cfg.URL == "" {
			return nil, fmt.Errorf("URL is required for SSE/HTTP transport")
		}

		// Configure DisableStandaloneSSE based on transport type.
		// - "http": Streamable HTTP request-response mode. Disable the standalone
		//   SSE stream to avoid compatibility issues with servers that don't
		//   support the optional GET listener.
		// - "sse": Bidirectional mode. Enable the standalone SSE stream to receive
		//   server-initiated notifications (e.g., ToolListChangedNotification).
		// - Empty or auto-detected: Defaults to "sse" behavior (standalone SSE enabled).
		disableStandaloneSSE := transportType == "http"

		logger.DebugCF("mcp", "Using SSE/HTTP transport",
			map[string]any{
				"server":               name,
				"url":                  cfg.URL,
				"disableStandaloneSSE": disableStandaloneSSE,
			})

		sseTransport := &mcp.StreamableClientTransport{
			Endpoint:             cfg.URL,
			DisableStandaloneSSE: disableStandaloneSSE,
		}

		// Bind credential headers and redirect policy to the configured origin.
		sseTransport.HTTPClient = &http.Client{
			Transport: &headerTransport{
				base:          http.DefaultTransport,
				headers:       cfg.Headers,
				initialOrigin: originFromURLString(cfg.URL),
			},
			CheckRedirect: sameOriginRedirectPolicy(cfg.URL),
		}
		if len(cfg.Headers) > 0 {
			logger.DebugCF("mcp", "Added custom HTTP headers",
				map[string]any{
					"server":       name,
					"header_count": len(cfg.Headers),
				})
		}

		transport = sseTransport
	case "stdio":
		if cfg.Command == "" {
			return nil, fmt.Errorf("command is required for stdio transport")
		}
		logger.DebugCF("mcp", "Using stdio transport",
			map[string]any{
				"server":  name,
				"command": cfg.Command,
			})
		// Create command with context
		cmd := exec.CommandContext(ctx, expandHomeCommandPath(cfg.Command), cfg.Args...)

		// Build environment variables with proper override semantics
		// Use a map to ensure config variables override file variables
		envMap := make(map[string]string)

		// Start with parent process environment, filtering out sensitive keys so
		// host credentials do not leak to arbitrary MCP subprocesses.
		for _, e := range cmd.Environ() {
			if idx := strings.Index(e, "="); idx > 0 {
				key := e[:idx]
				if isSensitiveEnvKey(key) {
					continue
				}
				envMap[key] = e[idx+1:]
			}
		}

		// Load environment variables from file if specified
		if cfg.EnvFile != "" {
			envVars, err := loadEnvFile(cfg.EnvFile)
			if err != nil {
				return nil, fmt.Errorf("failed to load env file %s: %w", cfg.EnvFile, err)
			}
			for k, v := range envVars {
				envMap[k] = v
			}
			logger.DebugCF("mcp", "Loaded environment variables from file",
				map[string]any{
					"server":    name,
					"envFile":   cfg.EnvFile,
					"var_count": len(envVars),
				})
		}

		// Environment variables from config override those from file
		for k, v := range cfg.Env {
			envMap[k] = v
		}

		// Convert map to slice
		env := make([]string, 0, len(envMap))
		for k, v := range envMap {
			env = append(env, fmt.Sprintf("%s=%s", k, v))
		}
		cmd.Env = env
		transport = &isolatedCommandTransport{Command: cmd}
	default:
		return nil, fmt.Errorf(
			"unsupported transport type: %s (supported: stdio, sse, http, streamable-http)",
			transportType,
		)
	}

	// Connect to server
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to connect: %w", err)
	}

	// Get server info
	initResult := session.InitializeResult()
	logger.InfoCF("mcp", "Connected to MCP server",
		map[string]any{
			"server":        name,
			"serverName":    initResult.ServerInfo.Name,
			"serverVersion": initResult.ServerInfo.Version,
			"protocol":      initResult.ProtocolVersion,
		})

	// List available tools if supported
	tools, err := listServerTools(ctx, name, session, initResult)
	if err != nil {
		_ = session.Close()
		return nil, err
	}

	return &ServerConnection{
		Name:    name,
		Config:  cfg,
		Client:  client,
		Session: session,
		Tools:   tools,
	}, nil
}

// GetServers returns all connected servers
func (m *Manager) GetServers() map[string]*ServerConnection {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string]*ServerConnection, len(m.servers))
	for k, v := range m.servers {
		result[k] = v
	}
	return result
}

// GetServer returns a specific server connection
func (m *Manager) GetServer(name string) (*ServerConnection, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	conn, ok := m.servers[name]
	return conn, ok
}

// CallTool calls a tool on a specific server
func (m *Manager) CallTool(
	ctx context.Context,
	serverName, toolName string,
	arguments map[string]any,
) (*mcp.CallToolResult, error) {
	m.mu.RLock()
	// The closed check and wg.Add happen under the same lock Close uses to
	// mark the manager closed, preventing Add/Wait races.
	if m.closed.Load() {
		m.mu.RUnlock()
		return nil, ErrManagerClosed
	}
	conn, ok := m.servers[serverName]
	if !ok {
		m.mu.RUnlock()
		return nil, fmt.Errorf("server %s not found", serverName)
	}
	m.wg.Add(1)
	m.beginInflightCall()
	m.mu.RUnlock()
	defer m.endInflightCall()

	params := &mcp.CallToolParams{
		Name:      toolName,
		Arguments: arguments,
	}

	result, err := conn.Session.CallTool(ctx, params)
	if err != nil {
		if shouldReconnectCallError(err) {
			logger.WarnCF("mcp", "MCP server session was lost during tool call, reconnecting",
				map[string]any{
					"server": serverName,
					"tool":   toolName,
					"error":  err.Error(),
				})

			reconnectedConn, reconnectErr := m.reconnectServer(ctx, serverName, conn)
			if reconnectErr != nil {
				return nil, fmt.Errorf("failed to recover lost MCP session: %w", reconnectErr)
			}

			result, err = reconnectedConn.Session.CallTool(ctx, params)
			if err == nil {
				return result, nil
			}
		}

		return nil, fmt.Errorf("failed to call tool: %w", err)
	}

	return result, nil
}

func listServerTools(
	ctx context.Context,
	name string,
	session *mcp.ClientSession,
	initResult *mcp.InitializeResult,
) ([]*mcp.Tool, error) {
	var tools []*mcp.Tool
	if initResult.Capabilities.Tools == nil {
		return tools, nil
	}

	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			logger.WarnCF("mcp", "Error listing tool",
				map[string]any{
					"server": name,
					"error":  err.Error(),
				})
			continue
		}
		tools = append(tools, tool)
	}

	logger.InfoCF("mcp", "Listed tools from MCP server",
		map[string]any{
			"server":    name,
			"toolCount": len(tools),
		})

	return tools, nil
}

func shouldReconnectCallError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, mcp.ErrSessionMissing) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), mcp.ErrSessionMissing.Error())
}

func (m *Manager) reconnectServer(
	ctx context.Context,
	serverName string,
	staleConn *ServerConnection,
) (*ServerConnection, error) {
	if staleConn == nil {
		return nil, fmt.Errorf("server %s not found", serverName)
	}

	staleConn.reconnectMu.Lock()
	defer staleConn.reconnectMu.Unlock()

	if m.closed.Load() {
		return nil, ErrManagerClosed
	}

	m.mu.RLock()
	currentConn, ok := m.servers[serverName]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("server %s not found", serverName)
	}
	if currentConn != staleConn {
		return currentConn, nil
	}

	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	connCtx := m.ensureBaseContext()
	freshConn, err := m.connectWithHook(connCtx, serverName, staleConn.Config)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	if m.closed.Load() {
		m.mu.Unlock()
		_ = freshConn.Session.Close()
		return nil, ErrManagerClosed
	}

	currentConn, ok = m.servers[serverName]
	if !ok {
		m.mu.Unlock()
		_ = freshConn.Session.Close()
		return nil, fmt.Errorf("server %s not found", serverName)
	}

	if currentConn == staleConn {
		m.servers[serverName] = freshConn
		staleToClose := staleConn
		m.mu.Unlock()
		_ = staleToClose.Session.Close()
		return freshConn, nil
	}

	m.mu.Unlock()
	_ = freshConn.Session.Close()
	return currentConn, nil
}

// Close closes all server connections, waiting at most the manager's close
// timeout for in-flight tool calls to finish.
func (m *Manager) Close() error {
	timeout := m.closeWaitTimeout
	if timeout <= 0 {
		timeout = defaultCloseWaitTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return m.CloseWithContext(ctx)
}

// CloseWithContext marks the manager closed, waits for in-flight CallTool
// calls until ctx is done, then closes all server connections. The lock is
// released while waiting so reconnect operations can finish without deadlock.
func (m *Manager) CloseWithContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	// Mark closed while holding mu so CallTool cannot register after the
	// closed check in the same critical section.
	m.mu.Lock()
	m.closed.Store(true)
	m.inflightMu.Lock()
	var idleCh chan struct{}
	if m.inflight > 0 {
		idleCh = m.idleCh
	}
	m.inflightMu.Unlock()
	m.mu.Unlock()

	var waitErr error
	if idleCh != nil {
		select {
		case <-idleCh:
		case <-ctx.Done():
			waitErr = fmt.Errorf("%w: %w", ErrCloseTimeout, ctx.Err())
		}
	}

	m.mu.Lock()
	cancel := m.baseCancel
	m.baseCancel = nil
	servers := m.servers
	m.servers = make(map[string]*ServerConnection)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	logger.InfoCF("mcp", "Closing all MCP server connections",
		map[string]any{
			"count": len(servers),
		})

	if waitErr != nil {
		// In-flight CallTool calls did not finish before ctx deadline. baseCtx has
		// already been canceled to terminate underlying subprocesses/transports;
		// close sessions asynchronously so a blocked transport cannot deadlock Close.
		for name, conn := range servers {
			if conn == nil || conn.Session == nil {
				continue
			}
			go func(serverName string, session *mcp.ClientSession) {
				if err := session.Close(); err != nil {
					logger.ErrorCF("mcp", "Failed to force-close server connection after timeout",
						map[string]any{
							"server": serverName,
							"error":  err.Error(),
						})
				}
			}(name, conn.Session)
		}
		return waitErr
	}

	var errs []error
	for name, conn := range servers {
		if conn == nil || conn.Session == nil {
			continue
		}
		if err := conn.Session.Close(); err != nil {
			logger.ErrorCF("mcp", "Failed to close server connection",
				map[string]any{
					"server": name,
					"error":  err.Error(),
				})
			errs = append(errs, fmt.Errorf("server %s: %w", name, err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("failed to close %d server(s): %w", len(errs), errors.Join(errs...))
	}

	return nil
}

func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	sensitiveSubstrings := []string{
		"API_KEY",
		"APIKEY",
		"SECRET",
		"TOKEN",
		"PASSWORD",
		"PASSWD",
		"PRIVATE_KEY",
		"CREDENTIAL",
		"ACCESS_KEY",
		"COOKIE",
		"SIGNING_KEY",
		"MASTER_KEY",
		"ENCRYPTION_KEY",
		"BEARER",
		"AUTH",
	}
	for _, sub := range sensitiveSubstrings {
		if strings.Contains(upper, sub) {
			return true
		}
	}
	sensitivePrefixes := []string{
		"AWS_",
		"OPENAI_",
		"ANTHROPIC_",
		"GEMINI_",
		"GOOGLE_API",
		"DEEPSEEK_",
		"OPENROUTER_",
		"QWEN_",
		"DASHSCOPE_",
		"ZHIPU_",
		"MOONSHOT_",
		"MINIMAX_",
		"VOLC_",
		"ARK_",
		"TAVILY_",
		"BRAVE_",
		"PERPLEXITY_",
		"ZHIHU_",
		"TELEGRAM_",
		"DISCORD_",
		"SLACK_",
		"FEISHU_",
		"LARK_",
		"DINGTALK_",
		"WEIXIN_",
		"WECHAT_",
		"QQ_",
		"MATRIX_",
		"WHATSAPP_",
	}
	for _, prefix := range sensitivePrefixes {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

func (m *Manager) beginInflightCall() {
	m.inflightMu.Lock()
	defer m.inflightMu.Unlock()
	if m.inflight == 0 {
		m.idleCh = make(chan struct{})
	}
	m.inflight++
}

func (m *Manager) endInflightCall() {
	m.inflightMu.Lock()
	m.inflight--
	if m.inflight == 0 && m.idleCh != nil {
		close(m.idleCh)
		m.idleCh = nil
	}
	m.inflightMu.Unlock()
	m.wg.Done()
}

// GetAllTools returns all tools from all connected servers
func (m *Manager) GetAllTools() map[string][]*mcp.Tool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string][]*mcp.Tool)
	for name, conn := range m.servers {
		if len(conn.Tools) > 0 {
			result[name] = conn.Tools
		}
	}
	return result
}
