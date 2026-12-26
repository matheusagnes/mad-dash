package connectors

// Watch calls a function at each step of a reading.
func Watch(at func(string)) { reached = at }
