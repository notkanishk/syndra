package main

import (
	"errors"
	"testing"
)

// TrueNAS 27 declares pool.dataset.get_quota's result as `list | object | int`
// (api/v27_0_0/pool_dataset.py, PoolDatasetGetQuotaResult, tag TS-27.0.1). The
// plugin passes its rows through filter_list(rows, filters, options)
// (plugins/pool_/dataset_quota.py), so an object is the answer to the `get`
// query option and an int the answer to `count`. This add-on sends neither: it
// gets the list, and the other two are a read it could not make.

// A row as PoolDatasetUserGroupQuota declares it at TS-27.0.1.
const quotaRow27 = `{"quota_type":"USER","id":3001,"name":"charlotte","used_bytes":10,"quota":53687091200,"obj_used":2,"obj_quota":0}`

const homeDataset = "pool/main/home_dir"

// getQuota27 answers get_quota with result, as written, and reads it at both
// call sites. It also holds what each one sends to TrueNAS.
func getQuota27(t *testing.T, result string) (table map[int64]PlaceUsage, owed bool, owedErr error) {
	t.Helper()
	s, m := homeServer(t, `[]`, map[string]string{"pool.dataset.get_quota": result}, nil)
	m.fakeRPC.verbatim = true

	// sent holds the call to n arguments: a fourth, the query options, is what
	// would get an object or an int back.
	sent := func(n int) {
		args, _ := lastCallParams(m, "pool.dataset.get_quota").([]any)
		if len(args) != n {
			t.Fatalf("get_quota sent %d arguments, want %d and no query options: %v", len(args), n, args)
		}
	}
	table = s.userQuotas(t.Context(), homeDataset)
	sent(2)
	desired := desiredState{managed: map[string]bool{FieldHomeQuota: true}, homeQuota: 53687091200}
	_, _, owed, owedErr = s.quotaOwed(t.Context(), desired, homePlace+"/charlotte", 3001)
	sent(3)
	return table, owed, owedErr
}

func TestGetQuotaListFrom27IsReadAtBothCallSites(t *testing.T) {
	table, owed, err := getQuota27(t, `[`+quotaRow27+`]`)
	if got, want := table[3001], (PlaceUsage{UsedBytes: 10, QuotaBytes: 53687091200}); got != want {
		t.Errorf("usage table = %+v, want %+v", got, want)
	}
	if err != nil || owed {
		t.Errorf("owed=%v err=%v, want the limit read as already set", owed, err)
	}
}

// The other declared shapes, and ones declared nowhere, are a read error: the
// usage table is nil (unknown), never a table of zeroes, and no limit is
// planned from them.
func TestGetQuotaInAnyOtherShapeIsAReadError(t *testing.T) {
	for name, result := range map[string]string{
		"object (get)":      quotaRow27,
		"int (count)":       `1`,
		"int zero (count)":  `0`,
		"string":            `"none"`,
		"list of ints":      `[1]`,
		"row without an id": `[{"used_bytes":10}]`,
		"null":              `null`,
	} {
		t.Run(name, func(t *testing.T) {
			table, owed, err := getQuota27(t, result)
			if table != nil {
				t.Errorf("usage table = %+v, want nil: not read", table)
			}
			if err == nil || owed {
				t.Fatalf("owed=%v err=%v, want a read error and nothing owed", owed, err)
			}
			if u := (*unexpectedReply)(nil); !errors.As(err, &u) && !errors.Is(err, errNoAnswer) {
				t.Errorf("err = %v, want the strict decode's refusal", err)
			}
		})
	}
}
