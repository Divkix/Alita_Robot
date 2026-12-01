//go:build testtools

package jobs

// Registered reports whether the job name is registered on the process
// registry, so other packages' tests can check what they register.
func Registered(name string) bool {
	std.mu.Lock()
	defer std.mu.Unlock()
	_, ok := std.jobs[name]
	return ok
}

// IsolateForTest swaps the process registry for an empty one and returns a
// function that puts the original back. A stop is permanent, so a test that
// starts and stops the registry, in a testing/synctest bubble too, uses it to
// leave the jobs other tests registered untouched.
func IsolateForTest() (restore func()) {
	previous := std
	std = &registry{}
	return func() { std = previous }
}
