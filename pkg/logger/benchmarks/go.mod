module github.com/yohimik/kit/pkg/logger/benchmarks

go 1.26

replace github.com/yohimik/kit/pkg/clock => ../../clock

replace github.com/yohimik/kit/pkg/logger => ..

require (
	github.com/rs/zerolog v1.35.1
	github.com/yohimik/kit/pkg/clock v1.0.0-rc.0
	github.com/yohimik/kit/pkg/logger v0.0.0
)

require (
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	golang.org/x/sys v0.29.0 // indirect
)
