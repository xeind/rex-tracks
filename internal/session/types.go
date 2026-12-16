// Package session holds the one record every adapter returns.
package session

// Session is one resumable conversation of a coding agent. It is also the
// JSON row that `rex-tracks list` prints.
//
// ResumeArgv is the command that reopens the session, one element per
// argument. The plugin passes it to `rex split` as it is, with no shell,
// so an adapter must build it only from an ID that passed its validator.
type Session struct {
	ID          string   `json:"id"`
	Agent       string   `json:"agent"`
	Title       string   `json:"title"`
	Cwd         string   `json:"cwd"`
	UpdatedUnix int64    `json:"updated_unix"`
	ResumeArgv  []string `json:"resume_argv"`
}

// Query says which sessions an adapter returns.
type Query struct {
	// Cwd is the folder whose sessions are wanted, as a clean absolute path.
	Cwd string
	// All returns the sessions of every folder; Cwd is then ignored.
	All bool
	// Limit is the most sessions an adapter returns, newest first.
	Limit int
}
