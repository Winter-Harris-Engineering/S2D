package cli

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

// fakeCLIOutput turns this test binary into a stand-in for a downloaded CLI:
// started with the variable set, it prints the value and exits. Update tests
// serve the test binary as the release asset, so they verify and install a
// real executable on Linux and Windows alike.
const fakeCLIOutput = "S2D_TEST_FAKE_CLI_OUTPUT"

func TestMain(m *testing.M) {
	if output, ok := os.LookupEnv(fakeCLIOutput); ok {
		fmt.Println(output)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// testBinary reads this test binary once for every update fixture.
var testBinary = sync.OnceValues(func() ([]byte, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})
