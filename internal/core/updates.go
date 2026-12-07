package core

// DefaultReleaseRepository publishes the official S2D releases. Installations
// check it for updates until an administrator selects another repository.
const DefaultReleaseRepository = "https://github.com/Winter-Harris-Engineering/S2D"

// UpdateSettings choose where an installation looks for new releases.
type UpdateSettings struct {
	Repository      string
	AutomaticChecks bool
	// Token is the encrypted access token for a private repository, or empty.
	Token []byte
}
