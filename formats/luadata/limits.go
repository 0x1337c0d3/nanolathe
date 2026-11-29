package luadata

// Limits bounds the work a single Lua evaluation (and any modules it loads
// via require) may perform. DefaultLimits matches formats.DefaultTDFLimits on
// byte and nesting bounds while adding step and cell budgets.
type Limits struct {
	MaxBytes      int
	MaxSteps      int
	MaxAllocCells int
	MaxCallDepth  int
}

// DefaultLimits returns conservative evaluation limits suitable for catalog,
// AI, and mod configuration files.
func DefaultLimits() Limits {
	return Limits{
		MaxBytes:      16 << 20,
		MaxSteps:      8 << 20,
		MaxAllocCells: 1 << 20,
		MaxCallDepth:  256,
	}
}

// Validate reports an ErrLimit error if any field in Limits is non-positive.
func (l Limits) Validate() error {
	if l.MaxBytes <= 0 || l.MaxSteps <= 0 || l.MaxAllocCells <= 0 || l.MaxCallDepth <= 0 {
		return &Error{
			Kind: ErrLimit,
			Msg:  "invalid evaluation limits: all bounds must be positive",
		}
	}
	return nil
}
