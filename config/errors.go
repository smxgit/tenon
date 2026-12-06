package config

// UnknownKeyError is a configuration key, or a TENON_ variable, that no
// Bind consumed: [Config.CheckUnused] returns one for each.
type UnknownKeyError struct {
	// Origin is the source that set it, such as application.yaml:3:9 or
	// env TENON_MAIL_FROM.
	Origin string
	// Key is the dotted path of a key from a file or a flag; "" for an
	// environment variable.
	Key string
	// Var is the name of an environment variable; "" otherwise.
	Var string
}

// Error says where the key or variable comes from.
func (e *UnknownKeyError) Error() string {
	if e.Var != "" {
		return e.Origin + ": no configuration key matches this variable"
	}
	return e.Origin + ": unknown key " + e.Key
}
