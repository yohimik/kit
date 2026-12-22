module github.com/yohimik/kit/pkg/graceful/benchmarks

go 1.26

replace github.com/yohimik/kit/pkg/graceful => ..

require github.com/yohimik/kit/pkg/graceful v0.0.0

require github.com/yohimik/kit/pkg/pubsub v1.0.0-rc.0 // indirect

replace github.com/yohimik/kit/pkg/pubsub => ../../pubsub
