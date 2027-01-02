package enabled

// Methods can share a name, so errors in them must be grouped by function and not by function name.
// The error messages below are all the same, but they come from different nil sources.

type first struct{}

type second struct{}

func (first) read() {
	mp := make(map[int]*int)
	_ = *mp[0] //want "deep read from local variable `mp` lacking guarding; dereferenced"
}

func (*second) read() {
	mp := make(map[int]*int)
	_ = *mp[0] //want "deep read from local variable `mp` lacking guarding; dereferenced"
}

func read() {
	mp := make(map[int]*int)
	_ = *mp[0] //want "deep read from local variable `mp` lacking guarding; dereferenced"
}

// A package can also have several init functions.

func init() {
	mp := make(map[int]*int)
	_ = *mp[0] //want "deep read from local variable `mp` lacking guarding; dereferenced"
}

func init() {
	mp := make(map[int]*int)
	_ = *mp[0] //want "deep read from local variable `mp` lacking guarding; dereferenced"
}

// Errors in the same function are still grouped.
func (first) readTwice() {
	mp := make(map[int]*int)
	_ = *mp[0] //want "Same nil source could also cause potential nil panic"
	_ = *mp[1]
}
