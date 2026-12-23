package example

type Server struct {
	Host, Region string
	Port         int
	TLS          bool
	Debug        *bool
	Children     map[string]Server
}
