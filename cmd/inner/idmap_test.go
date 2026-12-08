package main

import (
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

// writeSubID writes a /etc/subuid-style file and returns its path.
func writeSubID(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "subid")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// An id with no user name: readSubIDRange can only match it numerically.
const unnamedID = 987654

func TestReadSubIDRange(t *testing.T) {
	id := strconv.Itoa(unnamedID)
	cases := []struct {
		name               string
		content            string
		wantStart, wantCnt int
		wantErr            bool
	}{
		{"numeric match", id + ":100000:65536\n", 100000, 65536, false},
		{"first matching entry wins", id + ":100000:10\n" + id + ":200000:20\n", 100000, 10, false},
		{"comments and blank lines skipped", "# header\n\n  " + id + ":300000:5  \n", 300000, 5, false},
		{"malformed lines skipped", id + ":notanumber:5\n" + id + ":1\n" + id + ":400000:7\n", 400000, 7, false},
		{"other ids ignored", "1:100000:65536\n" + id + "0:1:1\n", 0, 0, true},
		{"empty file", "", 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, count, err := readSubIDRange(writeSubID(t, tc.content), unnamedID)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if start != tc.wantStart || count != tc.wantCnt {
				t.Errorf("range = (%d, %d), want (%d, %d)", start, count, tc.wantStart, tc.wantCnt)
			}
		})
	}
}

func TestReadSubIDRange_matchesByUserName(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatalf("user.Current: %v", err)
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		t.Fatalf("uid %q: %v", u.Uid, err)
	}
	path := writeSubID(t, "someoneelse:1:1\n"+u.Username+":500000:42\n")

	start, count, err := readSubIDRange(path, uid)

	if err != nil || start != 500000 || count != 42 {
		t.Errorf("readSubIDRange = (%d, %d, %v), want (500000, 42, nil)", start, count, err)
	}
}

func TestReadSubIDRange_missingFile_returnsError(t *testing.T) {
	if _, _, err := readSubIDRange(filepath.Join(t.TempDir(), "absent"), unnamedID); !os.IsNotExist(err) {
		t.Errorf("err = %v, want a not-exist error", err)
	}
}

func TestBuildIDMapArgs_withSubIDRange_mapsIdAndRangeOneToOne(t *testing.T) {
	path := writeSubID(t, strconv.Itoa(unnamedID)+":100000:65536\n")

	got := buildIDMapArgs(4242, unnamedID, path)

	id := strconv.Itoa(unnamedID)
	want := []string{"4242", id, id, "1", "100000", "100000", "65536"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildIDMapArgs = %q, want %q", got, want)
	}
}

func TestBuildIDMapArgs_withoutSubIDRange_mapsOnlyTheId(t *testing.T) {
	got := buildIDMapArgs(4242, unnamedID, filepath.Join(t.TempDir(), "absent"))

	id := strconv.Itoa(unnamedID)
	want := []string{"4242", id, id, "1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildIDMapArgs = %q, want %q", got, want)
	}
}
