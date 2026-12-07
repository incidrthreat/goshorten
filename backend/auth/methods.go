package auth

// methodPolicy declares, for one gRPC method, whether it mutates data and which
// API-key scope it needs. Every RPC in protos/url_service.proto must have an
// entry: TestEveryRPCHasPolicy fails when one is added without being classified.
type methodPolicy struct {
	// Mutates is true when the method changes state. Viewers (read-only
	// workspace members) may not call mutating methods.
	Mutates bool
	// Scope is the API-key scope required to call the method ("" = none beyond
	// a valid key).
	Scope string
}

const (
	scopeURLsRead   = "urls:read"
	scopeURLsWrite  = "urls:write"
	scopeKeysManage = "keys:manage"
)

var (
	readURLs   = methodPolicy{Mutates: false, Scope: scopeURLsRead}
	writeURLs  = methodPolicy{Mutates: true, Scope: scopeURLsWrite}
	readKeys   = methodPolicy{Mutates: false, Scope: scopeKeysManage}
	manageKeys = methodPolicy{Mutates: true, Scope: scopeKeysManage}
)

// methodPolicies is the explicit classification of every RPC.
var methodPolicies = map[string]methodPolicy{
	// Shortener service
	"/Shortener/CreateURL":        writeURLs,
	"/Shortener/GetURL":           readURLs, // public redirect lookup
	"/Shortener/GetStats":         readURLs,
	"/Shortener/UpdateURL":        writeURLs,
	"/Shortener/DeleteURL":        writeURLs,
	"/Shortener/ListURLs":         readURLs,
	"/Shortener/GetQRCode":        readURLs,
	"/Shortener/GetVisitSummary":  readURLs,
	"/Shortener/GetVisitsByDate":  readURLs,
	"/Shortener/GetVisitsByField": readURLs,
	"/Shortener/GetRecentVisits":  readURLs,
	"/Shortener/GetOrphanVisits":  readURLs,
	"/Shortener/ListTags":         readURLs,
	"/Shortener/CreateTag":        writeURLs,
	"/Shortener/RenameTag":        writeURLs,
	"/Shortener/DeleteTag":        writeURLs,
	"/Shortener/GetTagStats":      readURLs,
	"/Shortener/PreviewURL":       readURLs, // public

	// Auth service
	"/Auth/Login":              {Mutates: false},       // public
	"/Auth/OIDCAuthURL":        {Mutates: false},       // public
	"/Auth/OIDCCallback":       {Mutates: false},       // public
	"/Auth/ListOIDCProviders":  {Mutates: false},       // public
	"/Auth/CreateOIDCProvider": {true, scopeURLsWrite}, // also admin-only
	"/Auth/DeleteOIDCProvider": {true, scopeURLsWrite}, // also admin-only
	"/Auth/CreateAPIKey":       manageKeys,
	"/Auth/ListAPIKeys":        readKeys,
	"/Auth/RevokeAPIKey":       manageKeys,
	"/Auth/RollAPIKey":         manageKeys,
	"/Auth/GetCurrentUser":     {Mutates: false, Scope: scopeURLsRead},
}

// isWriteMethod reports whether a gRPC method mutates data. Unknown methods are
// treated as mutating, so an unclassified RPC fails closed for viewers.
func isWriteMethod(method string) bool {
	p, ok := methodPolicies[method]
	return !ok || p.Mutates
}

// methodToScope returns the API-key scope required for a method. Unknown
// methods require keys:manage (the most privileged scope) so they fail closed.
func methodToScope(method string) string {
	p, ok := methodPolicies[method]
	if !ok {
		return scopeKeysManage
	}
	return p.Scope
}
