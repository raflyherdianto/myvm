package hub

import (
	"bytes"
	"crypto/subtle"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"myvm/internal/buildinfo"
)

// metrics lets Prometheus read the current numbers. It only exists when a token is set, and
// the frontend image does not pass it on, so it stays inside the Docker network.
func (h *Hub) metrics(c *gin.Context) {
	token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(token), []byte(h.cfg.MetricsToken)) != 1 {
		c.Header("WWW-Authenticate", "Bearer")
		c.String(http.StatusUnauthorized, "token missing or wrong\n")
		return
	}
	vms, err := h.fleet(c.Request.Context())
	if err != nil {
		h.broken(c, err)
		return
	}
	open, err := h.store.Alerts(c.Request.Context(), 0)
	if err != nil {
		h.broken(c, err)
		return
	}
	var m exposition
	m.add("myvm_info", "Version of MyVM.", 1, "version", buildinfo.Version)
	m.add("myvm_alerts_open", "Alerts that have not ended.", float64(len(open)))
	for _, v := range vms {
		up := v.Link == "live"
		m.add("myvm_vm_up", "1 while the agent of the VM is connected.", one(up), "vm", v.Name)
		m.add("myvm_vm_last_seen_seconds", "When the VM was last heard of, as Unix time.", float64(v.LastSeen)/1000, "vm", v.Name)
		if !up || v.RAMTotalMB == 0 {
			continue // the last numbers say nothing about now
		}
		m.add("myvm_vm_cpu_percent", "CPU use of the VM.", v.CPUPct, "vm", v.Name)
		m.add("myvm_vm_memory_used_bytes", "RAM in use.", float64(v.RAMUsedMB<<20), "vm", v.Name)
		m.add("myvm_vm_memory_total_bytes", "RAM of the VM.", float64(v.RAMTotalMB<<20), "vm", v.Name)
		m.add("myvm_vm_storage_used_bytes", "Storage in use.", float64(v.DiskUsedMB<<20), "vm", v.Name)
		m.add("myvm_vm_storage_total_bytes", "Storage of the VM.", float64(v.DiskTotalMB<<20), "vm", v.Name)
		m.add("myvm_docker_up", "1 while Docker on the VM answers.", one(!v.DockerDown), "vm", v.Name)
		if v.DockerDown {
			continue
		}
		m.add("myvm_images", "Docker images on the VM.", float64(v.Images), "vm", v.Name)
		for _, w := range v.Containers {
			if w.State == "removed" {
				continue
			}
			m.add("myvm_container_running", "1 while the container runs.", one(w.State == "running"), "vm", v.Name, "container", w.Name)
			if w.State == "running" {
				m.add("myvm_container_cpu_percent", "CPU use of the container, as a share of the whole VM.", w.CPUPct, "vm", v.Name, "container", w.Name)
				m.add("myvm_container_memory_used_bytes", "RAM that the container uses.", w.RAMMB*(1<<20), "vm", v.Name, "container", w.Name)
			}
		}
	}
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", m.bytes())
}

func one(yes bool) float64 {
	if yes {
		return 1
	}
	return 0
}

// exposition is the text format of Prometheus. All lines of a metric have to be together.
type exposition struct {
	help  map[string]string
	lines map[string]*bytes.Buffer
}

var escapeLabel = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func (e *exposition) add(name, help string, value float64, labels ...string) {
	if e.lines == nil {
		e.help, e.lines = map[string]string{}, map[string]*bytes.Buffer{}
	}
	b := e.lines[name]
	if b == nil {
		b = &bytes.Buffer{}
		e.help[name], e.lines[name] = help, b
	}
	b.WriteString(name)
	for i := 0; i+1 < len(labels); i += 2 {
		sep := ","
		if i == 0 {
			sep = "{"
		}
		fmt.Fprintf(b, `%s%s="%s"`, sep, labels[i], escapeLabel.Replace(labels[i+1]))
	}
	if len(labels) > 0 {
		b.WriteByte('}')
	}
	b.WriteString(" " + strconv.FormatFloat(value, 'f', -1, 64) + "\n")
}

func (e *exposition) bytes() []byte {
	var out bytes.Buffer
	for _, name := range slices.Sorted(maps.Keys(e.lines)) {
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s gauge\n", name, e.help[name], name)
		out.Write(e.lines[name].Bytes())
	}
	return out.Bytes()
}
