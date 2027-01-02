package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/kewalaka/miniblue/internal/arm"
	"github.com/kewalaka/miniblue/internal/services/aci"
	"github.com/kewalaka/miniblue/internal/services/acr"
	"github.com/kewalaka/miniblue/internal/services/aks"
	"github.com/kewalaka/miniblue/internal/services/appconfig"
	"github.com/kewalaka/miniblue/internal/services/appgw"
	"github.com/kewalaka/miniblue/internal/services/apps"
	"github.com/kewalaka/miniblue/internal/services/auth"
	"github.com/kewalaka/miniblue/internal/services/authorization"
	"github.com/kewalaka/miniblue/internal/services/blob"
	"github.com/kewalaka/miniblue/internal/services/compute"
	"github.com/kewalaka/miniblue/internal/services/cosmosdb"
	"github.com/kewalaka/miniblue/internal/services/dbmysql"
	"github.com/kewalaka/miniblue/internal/services/dbpostgres"
	"github.com/kewalaka/miniblue/internal/services/deployments"
	"github.com/kewalaka/miniblue/internal/services/disks"
	"github.com/kewalaka/miniblue/internal/services/dns"
	"github.com/kewalaka/miniblue/internal/services/eventgrid"
	"github.com/kewalaka/miniblue/internal/services/identity"
	"github.com/kewalaka/miniblue/internal/services/keyvault"
	"github.com/kewalaka/miniblue/internal/services/loadbalancer"
	"github.com/kewalaka/miniblue/internal/services/metadata"
	"github.com/kewalaka/miniblue/internal/services/network"
	"github.com/kewalaka/miniblue/internal/services/networkinterfaces"
	"github.com/kewalaka/miniblue/internal/services/nsg"
	"github.com/kewalaka/miniblue/internal/services/policy"
	"github.com/kewalaka/miniblue/internal/services/publicip"
	"github.com/kewalaka/miniblue/internal/services/queue"
	"github.com/kewalaka/miniblue/internal/services/redis"
	"github.com/kewalaka/miniblue/internal/services/resourcegroups"
	"github.com/kewalaka/miniblue/internal/services/servicebus"
	"github.com/kewalaka/miniblue/internal/services/sites"
	"github.com/kewalaka/miniblue/internal/services/sqldb"
	"github.com/kewalaka/miniblue/internal/services/storageaccounts"
	"github.com/kewalaka/miniblue/internal/services/subscriptions"
	"github.com/kewalaka/miniblue/internal/services/table"
	"github.com/kewalaka/miniblue/internal/services/vm"
	"github.com/kewalaka/miniblue/internal/store"
)

type Server struct {
	router     *chi.Mux
	store      *store.Store
	armTypes   *arm.Registry
	armEngine  *arm.Engine
	services   []string
	aksHandler *aks.Handler
	routeTrie  *routeTrie
}

// New builds a server on an in-memory store.
func New() *Server {
	return NewWithStore(store.New())
}

// NewWithStore builds a server on the given store. Use store.Open to get a
// store whose schema stamp has been checked.
func NewWithStore(st *store.Store) *Server {
	s := &Server{
		router: chi.NewRouter(),
		store:  st,
	}
	s.setupMiddleware()
	s.setupRoutes()
	checkEngineOverlap(s.router, s.armTypes)
	// Build the case-insensitive routing trie AFTER all routes are registered,
	// then attach it via a final wrapper around the router. We can't put this
	// in setupMiddleware() because the trie depends on the route list.
	s.routeTrie = BuildRouteTrie(s.router)
	s.router.NotFound(armNotFound)
	s.router.MethodNotAllowed(armMethodNotAllowed)
	return s
}

func (s *Server) Handler() http.Handler {
	// CaseInsensitiveARM must wrap the router from the outside so it sees the
	// raw URL the client sent and can rewrite it to the canonical case before
	// chi's routing logic runs. Putting it inside chi.Use would still work for
	// matching, but middleware composition order makes external wrapping the
	// clearest contract.
	return CaseInsensitiveARM(s.routeTrie)(s.router)
}

// ARMRegistry returns the registry of resource types served by the ARM engine.
func (s *Server) ARMRegistry() *arm.Registry {
	return s.armTypes
}

// SaveState persists the store to disk if file-based persistence is active.
func (s *Server) SaveState() error {
	return s.store.Save()
}

// Shutdown lets services release external resources (Docker containers,
// etc.) before miniblue exits. Currently delegates to the AKS handler so
// real backend k3s clusters are torn down gracefully on SIGTERM/SIGINT.
func (s *Server) Shutdown(ctx context.Context) {
	if s.aksHandler != nil {
		s.aksHandler.Shutdown(ctx)
	}
}

// StartAutoSave starts periodic background saves for file-based persistence.
// Returns a stop function that must be called on shutdown.
func (s *Server) StartAutoSave(interval time.Duration) func() {
	return s.store.StartAutoSave(interval)
}

func (s *Server) setupMiddleware() {
	s.router.Use(CORS)
	s.router.Use(StructuredLogger)
	s.router.Use(safeRecover)
	s.router.Use(middleware.RequestID)
	s.router.Use(AzureHeaders)
	s.router.Use(APIVersionCheck)
	s.router.Use(ExtractPrincipal)
}

// safeRecover catches panics and returns a 500 error instead of crashing the server.
func safeRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rvr := recover(); rvr != nil {
				log.Printf("[PANIC] %s %s: %v", r.Method, r.URL.Path, rvr)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				// Status and headers are already committed.
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"error": map[string]interface{}{
						"code":    "InternalServerError",
						"message": "An unexpected error occurred. The server has recovered.",
					},
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// serviceEnabled checks if a service should be registered based on the SERVICES env var.
// If SERVICES is empty, all services are enabled. Otherwise only listed ones are.
func serviceEnabled(name string, allowed map[string]bool) bool {
	if allowed == nil {
		return true // no filter, enable all
	}
	return allowed[name]
}

// parseServicesFilter reads the SERVICES env var and returns a set of enabled service names.
// Returns nil if SERVICES is empty (meaning all services are enabled).
func parseServicesFilter() map[string]bool {
	env := os.Getenv("SERVICES")
	if env == "" {
		return nil
	}
	parts := strings.Split(env, ",")
	allowed := make(map[string]bool, len(parts))
	for _, p := range parts {
		name := strings.TrimSpace(p)
		if name != "" {
			allowed[name] = true
		}
	}
	if len(allowed) > 0 {
		names := make([]string, 0, len(allowed))
		for k := range allowed {
			names = append(names, k)
		}
		log.Printf("SERVICES filter active: %v", names)
	}
	return allowed
}

func parseDisableSharedKeyAuth() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MINIBLUE_DISABLE_SHAREDKEY_AUTH"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (s *Server) setupRoutes() {
	allowed := parseServicesFilter()
	disableSharedKeyAuth := parseDisableSharedKeyAuth()

	// The ARM engine serves only the types registered here and passes every
	// other path on. It must come before the authorization middleware, which
	// 404s Microsoft.Authorization paths it does not know.
	s.armTypes = arm.NewRegistry()
	if serviceEnabled("policy", allowed) {
		policy.Register(s.armTypes)
	}
	s.armEngine = arm.NewEngine(s.armTypes, arm.NewStore(s.store), arm.WithScopeExists(s.scopeExists))
	s.router.Use(s.armEngine.Middleware)

	var authorizationHandler *authorization.Handler
	if serviceEnabled("authorization", allowed) {
		authorizationHandler = authorization.NewHandler(s.store)
		s.router.Use(authorizationHandler.Middleware)
	}

	s.router.Get("/health", s.healthHandler)
	s.router.Get("/metrics", s.metricsHandler)
	s.router.Post("/_miniblue/reset", s.resetHandler)

	// Cloud metadata + auth (always registered -- core infrastructure)
	metadata.NewHandler(s.store).Register(s.router)
	auth.NewHandler(s.store).Register(s.router)

	// Subscriptions + tenants (always registered -- core infrastructure)
	subscriptions.NewHandler(s.store).Register(s.router)

	// Azure services (filterable via SERVICES env var)
	type namedService struct {
		name     string
		register func()
	}
	services := []namedService{
		{"resourcegroups", func() { resourcegroups.NewHandler(s.store, s.armEngine, s.rgCleaners()...).Register(s.router) }},
		{"blob", func() {
			blob.NewHandler(s.store, blob.WithDisableSharedKeyAuth(disableSharedKeyAuth)).Register(s.router)
		}},
		{"table", func() {
			table.NewHandler(s.store, table.WithDisableSharedKeyAuth(disableSharedKeyAuth)).Register(s.router)
		}},
		{"queue", func() { queue.NewHandler(s.store).Register(s.router) }},
		{"keyvault", func() { keyvault.NewHandler(s.store).Register(s.router) }},
		{"cosmosdb", func() { cosmosdb.NewHandler(s.store).Register(s.router) }},
		{"servicebus", func() { servicebus.NewHandler(s.store).Register(s.router) }},
		{"sites", func() { sites.NewHandler(s.store).Register(s.router) }},
		{"apps", func() { apps.NewHandler(s.store).Register(s.router) }},
		{"network", func() { network.NewHandler(s.store).Register(s.router) }},
		{"dns", func() { dns.NewHandler(s.store).Register(s.router) }},
		{"aci", func() { aci.NewHandler(s.store).Register(s.router) }},
		{"acr", func() { acr.NewHandler(s.store).Register(s.router) }},
		{"aks", func() {
			s.aksHandler = aks.NewHandler(s.store)
			s.aksHandler.Register(s.router)
		}},
		{"eventgrid", func() { eventgrid.NewHandler(s.store).Register(s.router) }},
		{"appconfig", func() { appconfig.NewHandler(s.store).Register(s.router) }},
		{"identity", func() { identity.NewHandler(s.store).Register(s.router) }},
		{"dbpostgres", func() { dbpostgres.NewHandler(s.store).Register(s.router) }},
		{"redis", func() { redis.NewHandler(s.store).Register(s.router) }},
		{"sqldb", func() { sqldb.NewHandler(s.store).Register(s.router) }},
		{"dbmysql", func() { dbmysql.NewHandler(s.store).Register(s.router) }},
		{"publicip", func() { publicip.NewHandler(s.store).Register(s.router) }},
		{"compute", func() { compute.NewHandler(s.store).Register(s.router) }},
		{"disks", func() { disks.NewHandler(s.store).Register(s.router) }},
		{"networkinterfaces", func() { networkinterfaces.NewHandler(s.store).Register(s.router) }},
		{"nsg", func() { nsg.NewHandler(s.store).Register(s.router) }},
		{"loadbalancer", func() { loadbalancer.NewHandler(s.store).Register(s.router) }},
		{"appgw", func() { appgw.NewHandler(s.store).Register(s.router) }},
		{"deployments", func() {
			// Dispatch through the case-insensitive wrapper so templated
			// resource types (e.g. microsoft.network/virtualnetworks) route.
			dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				s.Handler().ServeHTTP(w, r)
			})
			deployments.NewHandler(s.store, deployments.NewRouterDispatcher(dispatch)).Register(s.router)
		}},
		{"vm", func() { vm.NewHandler(s.store).Register(s.router) }},
	}
	// Always include core infrastructure in service list
	s.services = []string{"subscriptions", "tenants"}
	for _, svc := range services {
		if serviceEnabled(svc.name, allowed) {
			svc.register()
			s.services = append(s.services, svc.name)
		}
	}
	// ARM storage accounts (and nested blob container resources). Registered with blob for
	// backward compatibility when SERVICES=blob; also available via SERVICES=storageaccounts.
	if serviceEnabled("blob", allowed) || serviceEnabled("storageaccounts", allowed) {
		storageaccounts.NewHandler(s.store).Register(s.router)
		if allowed == nil || serviceEnabled("storageaccounts", allowed) {
			s.services = append(s.services, "storageaccounts")
		}
	}
	if serviceEnabled("authorization", allowed) {
		authorizationHandler.Register(s.router)
		s.services = append(s.services, "authorization")
	}
	if serviceEnabled("policy", allowed) {
		s.services = append(s.services, "policy")
	}
}

// scopeExists checks whether an ARM scope exists before the engine creates or
// updates a resource in it. Only resource groups are checked here until they
// migrate onto the engine.
func (s *Server) scopeExists(_ context.Context, scope arm.ID) (bool, error) {
	if !strings.EqualFold(scope.TypeName(), "Microsoft.Resources/resourceGroups") {
		return true, nil
	}
	sub, rg := scope.Parent().Name(), scope.Name()
	want := "rg:" + sub + ":" + rg
	if _, ok, err := s.store.Lookup(want); err != nil || ok {
		return ok, err
	}
	kvs, err := s.store.Scan("rg:")
	if err != nil {
		return false, err
	}
	for _, kv := range kvs {
		if strings.EqualFold(kv.Key, want) {
			return true, nil
		}
	}
	return false, nil
}

// rgCleaners lists the legacy per-service cleaners that run on resource group
// delete. vm must run before disks and networkinterfaces: it detaches them
// from their VMs first.
func (s *Server) rgCleaners() []resourcegroups.Cleaner {
	bind := func(clean func(*store.Store, string, string)) resourcegroups.Cleaner {
		return func(sub, rg string) { clean(s.store, sub, rg) }
	}
	return []resourcegroups.Cleaner{
		bind(network.CleanupRG),
		bind(sites.CleanupRG),
		bind(acr.CleanupRG),
		bind(eventgrid.CleanupRG),
		bind(dns.CleanupRG),
		bind(redis.CleanupRG),
		bind(dbpostgres.CleanupRG),
		bind(dbmysql.CleanupRG),
		bind(sqldb.CleanupRG),
		bind(aci.CleanupRG),
		bind(aks.CleanupRG),
		bind(vm.CleanupRG),
		bind(identity.CleanupRG),
		bind(nsg.CleanupRG),
		bind(publicip.CleanupRG),
		bind(disks.CleanupRG),
		bind(networkinterfaces.CleanupRG),
		bind(loadbalancer.CleanupRG),
		bind(appgw.CleanupRG),
		bind(storageaccounts.CleanupRG),
		bind(cosmosdb.CleanupRG),
		bind(servicebus.CleanupRG),
		bind(appconfig.CleanupRG),
		bind(keyvault.CleanupRG),
	}
}

func (s *Server) metricsHandler(w http.ResponseWriter, r *http.Request) {
	m := GetMetrics()
	uptime := time.Since(m.StartTime)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	// Status and headers are already committed.
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"uptime_seconds": int(uptime.Seconds()),
		"total_requests": m.TotalRequests.Load(),
		"total_errors":   m.TotalErrors.Load(),
		"error_rate":     fmt.Sprintf("%.2f%%", errorRate(m)),
		"store_backend":  storeBackendName(s.store),
	})
}

func errorRate(m *Metrics) float64 {
	total := m.TotalRequests.Load()
	if total == 0 {
		return 0
	}
	return float64(m.TotalErrors.Load()) / float64(total) * 100
}

func storeBackendName(st *store.Store) string {
	if os.Getenv("PERSISTENCE") == "1" {
		return "file"
	}
	if os.Getenv("DATABASE_URL") != "" {
		return "postgres"
	}
	return "memory"
}

func (s *Server) resetHandler(w http.ResponseWriter, r *http.Request) {
	s.store.Reset()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	// Status and headers are already committed.
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "reset",
		"message": "All state cleared",
	})
}

// Version is set at build time via ldflags.
var Version = "dev"

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	// Status and headers are already committed.
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":        "running",
		"services":      s.services,
		"service_count": len(s.services),
		"version":       Version,
	})
}
