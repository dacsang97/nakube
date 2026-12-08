package cluster

import (
	"context"
	"net/http"
	"sync"
	"testing"

	authv1 "k8s.io/api/authorization/v1"
)

func TestImpersonatedSessionActsAsUser(t *testing.T) {
	const user = "system:serviceaccount:ns:viewer"
	var mu sync.Mutex
	var seen []string
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Impersonate-User"))
		mu.Unlock()
		// The typed client may send protobuf; the answer only depends on
		// which identity asked.
		var review authv1.SelfSubjectAccessReview
		review.Kind, review.APIVersion = "SelfSubjectAccessReview", "authorization.k8s.io/v1"
		review.Status.Allowed = r.Header.Get("Impersonate-User") == ""
		writeJSON(t, w, review)
	}))
	imp, err := s.impersonated(user)
	if err != nil {
		t.Fatal(err)
	}
	check := AccessCheck{Verb: "delete", GVR: configMapsGVR, Namespace: "ns"}
	if ok, err := imp.CanI(context.Background(), check); err != nil || ok {
		t.Fatalf("impersonated CanI = %v, %v", ok, err)
	}
	if ok, err := s.CanI(context.Background(), check); err != nil || !ok {
		t.Fatalf("original CanI = %v, %v", ok, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0] != user || seen[1] != "" {
		t.Fatalf("Impersonate-User headers = %q", seen)
	}
	if s.cfg.Impersonate.UserName != "" {
		t.Fatal("impersonation leaked into the original session")
	}
}
