module github.com/yohimik/kit/pkg/flags/benchmarks

go 1.26

replace github.com/yohimik/kit/pkg/clock => ../../clock

replace github.com/yohimik/kit/pkg/config => ../../config

replace github.com/yohimik/kit/pkg/flags => ..

require (
	github.com/spf13/pflag v1.0.10
	github.com/yohimik/kit/pkg/config v0.0.0
	github.com/yohimik/kit/pkg/flags v0.0.0
)

require (
	github.com/kr/text v0.2.0 // indirect
	github.com/pelletier/go-toml/v2 v2.2.4 // indirect
	github.com/rogpeppe/go-internal v1.16.0 // indirect
	github.com/yohimik/kit/pkg/clock v1.0.0-rc.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)
