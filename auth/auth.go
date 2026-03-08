package auth

// Authenticator validates downstream user credentials.
type Authenticator interface {
	Authenticate(username, password string) bool
}

// MapAuth implements Authenticator using a static username→password map.
type MapAuth struct {
	accounts map[string]string
}

func NewMapAuth(accounts map[string]string) *MapAuth {
	return &MapAuth{accounts: accounts}
}

func (a *MapAuth) Authenticate(username, password string) bool {
	expected, ok := a.accounts[username]
	return ok && expected == password
}
