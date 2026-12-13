package pve_test

import (
	"io"
	"net/http"
	"slices"
	"testing"

	pve "github.com/Zippku/pve-sdk"
)

func TestBackupDefaults(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"viewer", `{"performance":"max-workers=16,pbs-entries-max=1048576","fleecing":"enabled=0","exclude-path":["/tmp","/run"],"storage":"local","future":42}`},
		{"server", `{"performance":{"pbs-entries-max":1048576,"max-workers":16},"fleecing":{"enabled":false},"exclude-path":"/tmp,/run","storage":"local","future":42}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `{"data":`+tc.body+`}`)
			}, pve.Config{})
			got, err := c.Node("n1").VZDumpDefaults(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got.Performance == nil || *got.Performance != "max-workers=16,pbs-entries-max=1048576" || got.Fleecing == nil || *got.Fleecing != "enabled=0" {
				t.Errorf("invalid backup defaults: %+v", got)
			}
			if got.Storage == nil || *got.Storage != "local" || !slices.Equal(got.ExcludePath, []string{"/tmp", "/run"}) || string(got.Extra["future"]) != "42" {
				t.Errorf("lost backup fields: %+v", got)
			}
		})
	}
}
