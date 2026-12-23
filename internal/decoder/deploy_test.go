package decoder_test

import (
	"os"
	"regexp"
	"testing"
)

// Restarting the app must not take the dongle back.
func TestAppUnitDoesNotPullInDecoder(t *testing.T) {
	pulls := regexp.MustCompile(`(?m)^(Wants|Requires|Requisite|BindsTo|PartOf|Upholds)=.*adsb-decoder`)
	for _, name := range []string{"adsb-explorer.service", "adsb-explorer-stage.service"} {
		unit, err := os.ReadFile("../../deploy/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if m := pulls.Find(unit); m != nil {
			t.Errorf("%s: %s", name, m)
		}
	}
}
