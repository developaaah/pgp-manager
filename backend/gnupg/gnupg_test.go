package gnupg

import (
	"maps"
	"testing"
)

func TestParseSecretFingerprints(t *testing.T) {
	const listing = `sec:u:255:22:AAAA:1:::u:::scESC:::+:::23::0:
fpr:::::::::AAAA01:
grp:::::::::FFFF:
ssb:u:255:18:BBBB:1::::::e:::+:::23:
fpr:::::::::BBBB01:
sec:u:255:22:CCCC:1:::u:::scESC:::#:::23::0:
fpr:::::::::CCCC01:
sec:u:255:22:DDDD:1:::u:::scESC:::D2760001240103:::23::0:
fpr:::::::::DDDD01:
sec:u:255:22:EEEE:1:::u:::scESC:::::::23::0:
fpr:::::::::EEEE01:
`
	want := map[string]bool{"aaaa01": true, "eeee01": true}

	if got := parseSecretFingerprints(listing); !maps.Equal(got, want) {
		t.Errorf("fingerprints = %v, want %v", got, want)
	}
}
