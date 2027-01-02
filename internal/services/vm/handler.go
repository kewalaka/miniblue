package vm

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

// Handler serves Azure Virtual Machines (Microsoft.Compute/virtualMachines)
// endpoints. Each VM is backed by a Docker container; without Docker the
// handler runs in stub mode like ACI: records are fully manageable through
// the API, runtime operations return 409 DockerUnavailable.
type Handler struct {
	store       *store.Store
	dockerAvail bool
}

// NewHandler creates a new VM handler, probing Docker availability once at
// startup. MINIBLUE_DISABLE_DOCKER forces stub mode (used by tests to stay
// deterministic on machines that do have Docker).
func NewHandler(s *store.Store) *Handler {
	h := &Handler{store: s}
	if os.Getenv("MINIBLUE_DISABLE_DOCKER") == "" {
		h.dockerAvail = checkDocker()
	}
	if h.dockerAvail {
		log.Println("[vm] Docker is available – virtual machines will use real containers")
	} else {
		log.Println("[vm] Docker is NOT available – virtual machines will be stub-only")
	}
	return h
}

// Register mounts all VM ARM routes on the given router.
func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Compute/virtualMachines", func(r chi.Router) {
		r.Get("/", h.ListVMs)
		r.Route("/{vmName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateVM)
			r.Patch("/", h.UpdateVM)
			r.Get("/", h.GetVM)
			r.Delete("/", h.DeleteVM)
			r.Get("/instanceView", h.GetInstanceView)
			r.Post("/start", h.StartVM)
			r.Post("/powerOff", h.PowerOffVM)
			r.Post("/restart", h.RestartVM)
			r.Post("/deallocate", h.DeallocateVM)
			r.Post("/redeploy", h.RedeployVM)
			r.Post("/runCommand", h.RunCommand)
			r.Get("/logs", h.GetLogs)
			r.Route("/extensions", func(r chi.Router) {
				r.Get("/", h.ListExtensions)
				r.Route("/{extensionName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateExtension)
					r.Patch("/", h.UpdateExtension)
					r.Get("/", h.GetExtension)
					r.Delete("/", h.DeleteExtension)
				})
			})
			r.Route("/services", func(r chi.Router) {
				r.Get("/", h.ListServices)
				r.Route("/{serviceName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateService)
					r.Get("/", h.GetService)
					r.Delete("/", h.DeleteService)
				})
			})
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Compute/virtualMachines", h.ListAllVMs)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if _, err := w.Write(append(raw, '\n')); err != nil {
		log.Printf("[vm] write response: %v", err)
	}
}

func (h *Handler) getVM(sub, rg, name string) (map[string]interface{}, bool, error) {
	return store.GetAs[map[string]interface{}](h.store, vmKey(sub, rg, name))
}

// refreshVM reconciles the stored power state with the real container state,
// so the API never reports "running" for a container that no longer runs
// (e.g. after an emulator or host restart). A stopped container keeps a
// stored "deallocated": Docker cannot tell the two apart.
func (h *Handler) refreshVM(rec map[string]interface{}) {
	if !h.dockerAvail {
		return
	}
	mb := getMinibluProps(rec)
	containerName, _ := mb["containerName"].(string)
	if containerName == "" {
		return
	}
	switch {
	case dockerInspectRunning(containerName):
		mb["powerState"] = stateRunning
	case powerState(rec) != stateDeallocated:
		mb["powerState"] = stateStopped
	}
}

func (h *Handler) serviceRecords(sub, rg, vmName string) ([]map[string]interface{}, error) {
	entries, err := h.store.Scan("vmsvc:" + sub + ":" + rg + ":" + vmName + ":")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]interface{}, 0, len(entries))
	for _, kv := range entries {
		var rec map[string]interface{}
		if err := json.Unmarshal(kv.Value, &rec); err != nil {
			return nil, err
		}
		if rec != nil {
			out = append(out, rec)
		}
	}
	return out, nil
}

func dockerUnavailable(w http.ResponseWriter) {
	azerr.WriteError(w, http.StatusConflict, "DockerUnavailable",
		"This operation requires the Docker backend, which is not available. Start the Docker daemon and restart miniblue to use real virtual machines.")
}

// decodeBody tolerates an empty request body (everything on a VM is
// defaultable except the name, which comes from the URL).
func decodeBody(r *http.Request) (map[string]interface{}, error) {
	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		if errors.Is(err, io.EOF) {
			return map[string]interface{}{}, nil
		}
		return nil, err
	}
	if input == nil {
		input = map[string]interface{}{}
	}
	return input, nil
}

// ---------------------------------------------------------------------------
// VM CRUD
// ---------------------------------------------------------------------------

func (h *Handler) CreateOrUpdateVM(w http.ResponseWriter, r *http.Request) {
	h.writeVM(w, r, false)
}

func (h *Handler) UpdateVM(w http.ResponseWriter, r *http.Request) {
	h.writeVM(w, r, true)
}

// writeVM implements PUT (create or full update) and PATCH (merge into an
// existing VM). Updates are in place: the backing container is not re-imaged.
func (h *Handler) writeVM(w http.ResponseWriter, r *http.Request, patch bool) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "vmName")

	input, err := decodeBody(r)
	if err != nil {
		azerr.BadRequest(w, "Could not parse request body: "+err.Error())
		return
	}

	_, rgExists, err := h.store.Lookup("rg:" + sub + ":" + rg)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !rgExists {
		azerr.WriteError(w, http.StatusNotFound, "ResourceGroupNotFound",
			"Resource group '"+rg+"' could not be found.")
		return
	}

	existing, exists, err := h.getVM(sub, rg, name)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if patch && !exists {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", name)
		return
	}

	identityBlock, badReq, err := resolveIdentityBlock(h.store, input)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if badReq != "" {
		azerr.BadRequest(w, badReq)
		return
	}
	_, hasIdentity := input["identity"]

	var image string
	if !exists {
		// An unmappable image only blocks VMs that need a container; in stub
		// mode the record is still accepted so ARM-only workflows (Windows
		// images, Terraform plans) keep working.
		if image, err = resolveImage(asMap(input["properties"])); err != nil && h.dockerAvail {
			azerr.BadRequest(w, err.Error())
			return
		}
	}
	suppliedManagedDisk := requestHasManagedDiskID(input)
	if patch {
		input = mergePatch(existing, input)
	}
	if exists {
		h.refreshVM(existing)
	}

	rec := buildVMRecord(sub, rg, name, input, existing, image)
	diskConflict, err := osDiskConflict(h.store, sub, rg, suppliedManagedDisk, rec)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if diskConflict != "" {
		azerr.WriteError(w, http.StatusConflict, "OperationNotAllowed",
			"Disk "+diskConflict+" already exists in resource group "+rg+". Only CreateOption.Attach is supported.")
		return
	}
	if hasIdentity {
		if identityBlock == nil {
			delete(rec, "identity")
		} else {
			rec["identity"] = identityBlock
		}
		appendProvisionEvent(rec, "identity assignments updated")
	}

	key := vmKey(sub, rg, name)
	status := http.StatusOK
	if exists {
		appendProvisionEvent(rec, "virtual machine updated")
	} else {
		status = http.StatusCreated
		secret := uuid.NewString()
		rec["_identitySecret"] = secret
		rec["_networkName"] = vmNetworkName(rg, name)
		appendProvisionEvent(rec, "virtual machine created%s", imageSuffix(image))

		if h.dockerAvail {
			if err := h.startContainer(rg, name, image, secret); err != nil {
				azerr.WriteError(w, http.StatusConflict, "ContainerStartFailed", err.Error())
				return
			}
			appendProvisionEvent(rec, "compute environment started (container %s)", vmContainerName(rg, name))
		}
		if err := h.store.Put(secretKey(secret), map[string]interface{}{"vmKey": key}); err != nil {
			azerr.Write(w, err)
			return
		}
	}

	if err := h.store.Put(key, rec); err != nil {
		azerr.Write(w, err)
		return
	}
	if err := syncDependencies(h.store, sub, rg, suppliedManagedDisk, rec); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, status, vmView(rec, false))
}

// startContainer creates the VM's network and container. It fails fast and
// leaves nothing behind (unlike ACI's silent stub fallback): a VM whose
// compute environment never started must not exist.
func (h *Handler) startContainer(rg, name, image, secret string) error {
	network := vmNetworkName(rg, name)
	containerName := vmContainerName(rg, name)
	if err := dockerNetworkCreate(network); err != nil {
		return err
	}
	// A stale container with the same name would make `docker run` fail;
	// remove leftovers from a previous unclean delete first.
	dockerRemove(containerName)
	_, err := dockerRun(runOpts{
		name:    containerName,
		image:   image,
		env:     identityEnv(secret),
		network: network,
		// Portable keep-alive: busybox sleep (alpine) rejects "infinity".
		cmd: []string{"sh", "-c", "while true; do sleep 3600; done"},
	})
	if err != nil {
		dockerNetworkRemove(network)
	}
	return err
}

func (h *Handler) GetVM(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "vmName")

	rec, ok, err := h.getVM(sub, rg, name)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", name)
		return
	}
	h.refreshVM(rec)
	if err := h.store.Put(vmKey(sub, rg, name), rec); err != nil {
		azerr.Write(w, err)
		return
	}
	expand := strings.EqualFold(r.URL.Query().Get("$expand"), "instanceView")
	writeJSON(w, http.StatusOK, vmView(rec, expand))
}

func (h *Handler) GetInstanceView(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "vmName")

	rec, ok, err := h.getVM(sub, rg, name)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", name)
		return
	}
	h.refreshVM(rec)
	writeJSON(w, http.StatusOK, instanceViewFor(powerState(rec)))
}

func (h *Handler) listVMs(w http.ResponseWriter, prefix string) {
	entries, err := h.store.Scan(prefix)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	value := make([]interface{}, 0, len(entries))
	for _, kv := range entries {
		var rec map[string]interface{}
		if err := json.Unmarshal(kv.Value, &rec); err != nil {
			azerr.Write(w, err)
			return
		}
		if rec == nil {
			continue
		}
		h.refreshVM(rec)
		value = append(value, publicView(rec))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": value})
}

func (h *Handler) ListVMs(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	h.listVMs(w, "vm:"+sub+":"+rg+":")
}

func (h *Handler) ListAllVMs(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	h.listVMs(w, "vm:"+sub+":")
}

func (h *Handler) DeleteVM(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "vmName")

	rec, ok, err := h.getVM(sub, rg, name)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", name)
		return
	}

	if h.dockerAvail {
		services, err := h.serviceRecords(sub, rg, name)
		if err != nil {
			azerr.Write(w, err)
			return
		}
		for _, svc := range services {
			if cn, _ := svc["_containerName"].(string); cn != "" {
				dockerRemove(cn)
			}
		}
		dockerRemove(vmContainerName(rg, name))
		dockerNetworkRemove(vmNetworkName(rg, name))
	}

	// Attached user disks and NICs survive the VM; only the auto-created OS
	// disk goes with it.
	if err := removeDependencies(h.store, sub, rg, rec); err != nil {
		azerr.Write(w, err)
		return
	}
	if _, err := h.store.RemovePrefix("vmsvc:" + sub + ":" + rg + ":" + name + ":"); err != nil {
		azerr.Write(w, err)
		return
	}
	if _, err := h.store.RemovePrefix(extensionKey(sub, rg, name, "")); err != nil {
		azerr.Write(w, err)
		return
	}
	if secret, _ := rec["_identitySecret"].(string); secret != "" {
		if _, err := h.store.Remove(secretKey(secret)); err != nil {
			azerr.Write(w, err)
			return
		}
	}
	if _, err := h.store.Remove(vmKey(sub, rg, name)); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Power actions
// ---------------------------------------------------------------------------

// powerTargets maps each power action to the state the VM ends up in.
var powerTargets = map[string]string{
	"start":      stateRunning,
	"powerOff":   stateStopped,
	"deallocate": stateDeallocated,
	"restart":    stateRunning,
	"redeploy":   stateRunning,
}

// powerAction moves the VM to the action's target state. With Docker the
// container is started/stopped for real; in stub mode only the recorded state
// changes. Both return 200 with the VM, the contract the Docker backend
// already shipped with.
func (h *Handler) powerAction(w http.ResponseWriter, r *http.Request, action string) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "vmName")

	rec, ok, err := h.getVM(sub, rg, name)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", name)
		return
	}

	target := powerTargets[action]
	if h.dockerAvail {
		if err := h.applyContainerPower(rec, sub, rg, name, action); err != nil {
			azerr.WriteError(w, http.StatusConflict, "ContainerStartFailed", err.Error())
			return
		}
	}
	// Docker cannot tell stopped from deallocated, so a non-running target is
	// authoritative.
	if target != stateRunning || !h.dockerAvail {
		getMinibluProps(rec)["powerState"] = target
	}

	appendProvisionEvent(rec, "power action %s completed (state %s)", action, powerState(rec))
	if err := h.store.Put(vmKey(sub, rg, name), rec); err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, publicView(rec))
}

func (h *Handler) applyContainerPower(rec map[string]interface{}, sub, rg, name, action string) error {
	containerName := vmContainerName(rg, name)
	services, err := h.serviceRecords(sub, rg, name)
	if err != nil {
		return err
	}

	stop := func() error {
		for _, svc := range services {
			if cn, _ := svc["_containerName"].(string); cn != "" {
				if stopErr := dockerStop(cn); stopErr != nil {
					log.Printf("[vm] stop service container %s: %v", cn, stopErr)
				}
			}
		}
		return dockerStop(containerName)
	}
	start := func() error {
		if err := dockerStart(containerName); err != nil {
			return err
		}
		for _, svc := range services {
			if cn, _ := svc["_containerName"].(string); cn != "" {
				if startErr := dockerStart(cn); startErr != nil {
					log.Printf("[vm] start service container %s: %v", cn, startErr)
				}
			}
		}
		return nil
	}

	h.refreshVM(rec)
	running := powerState(rec) == stateRunning
	switch action {
	case "start":
		if !running {
			err = start()
		}
	case "powerOff", "deallocate":
		if running {
			err = stop()
		}
	case "restart", "redeploy":
		if stopErr := stop(); stopErr != nil {
			log.Printf("[vm] stop container before %s: %v", action, stopErr)
		}
		err = start()
	}
	if err == nil {
		h.refreshVM(rec)
	}
	return err
}

func (h *Handler) StartVM(w http.ResponseWriter, r *http.Request) {
	h.powerAction(w, r, "start")
}

func (h *Handler) PowerOffVM(w http.ResponseWriter, r *http.Request) {
	h.powerAction(w, r, "powerOff")
}

func (h *Handler) RestartVM(w http.ResponseWriter, r *http.Request) {
	h.powerAction(w, r, "restart")
}

func (h *Handler) DeallocateVM(w http.ResponseWriter, r *http.Request) {
	h.powerAction(w, r, "deallocate")
}

func (h *Handler) RedeployVM(w http.ResponseWriter, r *http.Request) {
	h.powerAction(w, r, "redeploy")
}

func imageSuffix(image string) string {
	if image == "" {
		return ""
	}
	return " (image " + image + ")"
}
