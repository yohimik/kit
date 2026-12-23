module github.com/yohimik/kit/pkg/service/benchmarks

go 1.26

replace (
	github.com/yohimik/kit/pkg/clock => ../../clock
	github.com/yohimik/kit/pkg/config => ../../config
	github.com/yohimik/kit/pkg/flags => ../../flags
	github.com/yohimik/kit/pkg/graceful => ../../graceful
	github.com/yohimik/kit/pkg/logger => ../../logger
	github.com/yohimik/kit/pkg/pubsub => ../../pubsub
	github.com/yohimik/kit/pkg/service => ..
)

require github.com/yohimik/kit/pkg/service v0.0.0

require (
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/pelletier/go-toml/v2 v2.2.4 // indirect
	github.com/rs/zerolog v1.35.1 // indirect
	github.com/yohimik/kit/pkg/clock v1.0.0-rc.0 // indirect
	github.com/yohimik/kit/pkg/config v1.0.0-rc.0 // indirect
	github.com/yohimik/kit/pkg/flags v1.0.0-rc.0 // indirect
	github.com/yohimik/kit/pkg/graceful v1.0.0-rc.0 // indirect
	github.com/yohimik/kit/pkg/logger v1.0.0-rc.0 // indirect
	github.com/yohimik/kit/pkg/pubsub v1.0.0-rc.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)
