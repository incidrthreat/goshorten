package auth

import (
	"testing"

	pb "github.com/incidrthreat/goshorten/backend/pb"
	"google.golang.org/grpc"
)

// TestEveryRPCHasPolicy fails when an RPC is added to the proto without an
// explicit entry in methodPolicies, so the viewer read-only check and API-key
// scopes can never silently miss a new method.
func TestEveryRPCHasPolicy(t *testing.T) {
	seen := map[string]bool{}
	for _, desc := range []grpc.ServiceDesc{pb.Shortener_ServiceDesc, pb.Auth_ServiceDesc} {
		if len(desc.Streams) > 0 {
			t.Errorf("%s has streaming RPCs; the interceptor only covers unary calls", desc.ServiceName)
		}
		for _, m := range desc.Methods {
			full := "/" + desc.ServiceName + "/" + m.MethodName
			seen[full] = true
			if _, ok := methodPolicies[full]; !ok {
				t.Errorf("%s has no entry in methodPolicies (auth/methods.go)", full)
			}
		}
	}
	for m := range methodPolicies {
		if !seen[m] {
			t.Errorf("methodPolicies lists %s, which is not an RPC", m)
		}
	}
}

func TestViewerWriteCheck(t *testing.T) {
	writes := []string{
		"/Shortener/CreateURL", "/Shortener/UpdateURL", "/Shortener/DeleteURL",
		"/Shortener/CreateTag", "/Shortener/RenameTag", "/Shortener/DeleteTag",
		"/Auth/CreateAPIKey", "/Auth/RevokeAPIKey", "/Auth/RollAPIKey",
		"/Shortener/SomeFutureMethod", // unknown fails closed
	}
	for _, m := range writes {
		if !isWriteMethod(m) {
			t.Errorf("isWriteMethod(%s) = false, want true", m)
		}
	}
	reads := []string{"/Shortener/ListURLs", "/Shortener/GetStats", "/Auth/ListAPIKeys", "/Auth/GetCurrentUser"}
	for _, m := range reads {
		if isWriteMethod(m) {
			t.Errorf("isWriteMethod(%s) = true, want false", m)
		}
	}
}

func TestAPIKeyScopes(t *testing.T) {
	want := map[string]string{
		"/Shortener/CreateURL": "urls:write",
		"/Shortener/RenameTag": "urls:write",
		"/Shortener/ListURLs":  "urls:read",
		"/Auth/CreateAPIKey":   "keys:manage",
		"/Auth/ListAPIKeys":    "keys:manage",
		"/Auth/RollAPIKey":     "keys:manage",
		"/Shortener/Unknown":   "keys:manage",
	}
	for m, scope := range want {
		if got := methodToScope(m); got != scope {
			t.Errorf("methodToScope(%s) = %q, want %q", m, got, scope)
		}
	}
}
