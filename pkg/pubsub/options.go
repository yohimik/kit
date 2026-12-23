package pubsub

// StaticOptions configures a single event with fixed registrations.
type StaticOptions struct{}

// NewStatic returns an event that freezes on its first trigger.
func NewStatic(StaticOptions) *Static { return new(Static) }

// DynamicOptions configures a single event with replaceable registrations.
type DynamicOptions struct{}

// NewDynamic returns an event that accepts changes between triggers.
func NewDynamic(DynamicOptions) *Dynamic { return new(Dynamic) }

// StaticPoolOptions configures a keyed pool with fixed registrations.
type StaticPoolOptions struct{}

// NewStaticPool returns a pool that freezes on its first valid trigger.
func NewStaticPool(StaticPoolOptions) *StaticPool { return new(StaticPool) }

// DynamicPoolOptions configures a keyed pool with mutable registrations.
type DynamicPoolOptions struct{}

// NewDynamicPool returns a pool that accepts changes between triggers.
func NewDynamicPool(DynamicPoolOptions) *DynamicPool { return new(DynamicPool) }
