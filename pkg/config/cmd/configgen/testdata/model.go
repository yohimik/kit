package example

//go:generate go run github.com/yohimik/kit/pkg/config/cmd/configgen -type Config

type Config struct {
	Name     string `json:"other" config:"displayName,omitempty"`
	Ports    map[string]int
	Enabled  map[string]bool
	Env      map[string]string
	Extra    map[string]any
	Servers  map[string]Server
	Peers    map[string]*Server
	Labels   map[string]map[string][]string
	Primary  Server
	Optional *Server
	Replicas []Server
	Retries  []int
	Skip     chan int `config:"-"`
	internal func()
}
