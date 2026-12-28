package main

import (
	"errors"
	"maps"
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

const homePlaceDataset = "pool/main/home_dir"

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
	table = s.userQuotas(t.Context(), homePlaceDataset)
	sent(2)
	desired := desiredState{managed: map[string]bool{FieldHomeQuota: true}, homeQuota: 53687091200}
	_, _, owed, owedErr = s.quotaOwed(t.Context(), s.readHomeMap(t.Context()), desired, homePlace+"/charlotte", 3001)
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

// quota_cb (plugins/pool_/dataset_quota.py) sets a row's used_bytes and quota
// only from the ZFS userspace entry that exists, so either, or both, is absent
// (obj_used and obj_quota likewise; neither is read here). Absent is ZFS's
// zero: nothing saved, no limit.
func TestGetQuotaRowsMissingWhatZFSDoesNotReport(t *testing.T) {
	for name, tc := range map[string]struct {
		row  string
		want PlaceUsage
		owed bool // against the 50 GiB the roles want
	}{
		"quota, no used_bytes": {`{"id":3001,"quota":53687091200}`, PlaceUsage{QuotaBytes: 53687091200}, false},
		"used_bytes, no quota": {`{"id":3001,"used_bytes":10,"obj_used":2}`, PlaceUsage{UsedBytes: 10}, true},
		"neither":              {`{"id":3001,"obj_used":2}`, PlaceUsage{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			table, owed, err := getQuota27(t, `[`+tc.row+`]`)
			if got, ok := table[3001]; !ok || got != tc.want {
				t.Errorf("usage table = %+v, want %+v for 3001", table, tc.want)
			}
			if err != nil || owed != tc.owed {
				t.Errorf("owed=%v err=%v, want owed=%v", owed, err, tc.owed)
			}
		})
	}
}

func TestGetQuotaOneShortRowDoesNotLoseTheTable(t *testing.T) {
	table, _, err := getQuota27(t, `[`+quotaRow27+`,{"id":3002,"quota":7},{"id":3003,"used_bytes":9},{"id":3004}]`)
	want := map[int64]PlaceUsage{
		3001: {UsedBytes: 10, QuotaBytes: 53687091200},
		3002: {QuotaBytes: 7},
		3003: {UsedBytes: 9},
		3004: {},
	}
	if err != nil || !maps.Equal(table, want) {
		t.Errorf("usage table = %+v err=%v, want %+v", table, err, want)
	}
}

// Only absence gets ZFS's zero: a field that is there must be a number.
func TestGetQuotaPresentButNotANumberIsAReadError(t *testing.T) {
	for _, row := range []string{
		`{"id":3001,"used_bytes":null}`,
		`{"id":3001,"used_bytes":"10"}`,
		`{"id":3001,"used_bytes":10,"quota":null}`,
		`{"id":3001,"used_bytes":10,"quota":"0"}`,
	} {
		t.Run(row, func(t *testing.T) {
			table, owed, err := getQuota27(t, `[`+quotaRow27+`,`+row+`]`)
			if u := (*unexpectedReply)(nil); table != nil || owed || !errors.As(err, &u) {
				t.Errorf("table=%+v owed=%v err=%v, want the strict decode's refusal", table, owed, err)
			}
		})
	}
}
