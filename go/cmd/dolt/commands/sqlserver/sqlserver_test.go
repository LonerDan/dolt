// Copyright 2026 Dolthub, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package sqlserver

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dolthub/dolt/go/cmd/dolt/cli"
	"github.com/dolthub/dolt/go/libraries/utils/filesys"
)

// TestConfigDashStdin verifies the `--config -` (read yaml config from stdin)
// contract: both flag forms parse, the old --config-stdin flag is gone, a
// duplicate --config is rejected, and GetDataDirPreStart honors the stdin
// config's data_dir.
//
// This test must be the only one that triggers readStdinConfigData in this
// package: it reads the real os.Stdin exactly once per process (sync.Once).
func TestConfigDashStdin(t *testing.T) {
	ap := SqlServerCmd{}.ArgParser()

	// `--config -` and `--config=-` both parse, with `-` as the value.
	for _, args := range [][]string{
		{"--config", "-", "--socket-activation"},
		{"--config=-"},
	} {
		apr, err := cli.ParseArgs(ap, args, nil)
		require.NoError(t, err)
		val, ok := apr.GetValue(configFileFlag)
		require.True(t, ok, "args %v: --config not set", args)
		require.Equal(t, stdinConfigArg, val, "args %v", args)
	}

	// A duplicate --config is rejected by the arg parser; this replaces the
	// former --config/--config-stdin mutual-exclusion check.
	_, err := cli.ParseArgs(ap, []string{"--config", "a.yaml", "--config", "-"}, nil)
	require.Error(t, err)

	// The removed flag is now an unknown argument.
	_, err = cli.ParseArgs(ap, []string{"--config-stdin"}, nil)
	require.Error(t, err)

	// `--config -` reads the yaml config from stdin.
	r, w, err := os.Pipe()
	require.NoError(t, err)
	_, err = w.WriteString("data_dir: mystdin_datadir\n")
	require.NoError(t, err)
	require.NoError(t, w.Close())

	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin })

	fs := filesys.EmptyInMemFS(t.TempDir())
	dir, err := GetDataDirPreStart(fs, []string{"--config", "-"})
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(dir, "mystdin_datadir"), "got %q", dir)
}

// TestSocketActivationConfigPrecedence documents that --socket-activation
// follows the same rule as every other sql-server flag: when --config
// (file or stdin) is given, the yaml config wins and command line
// parameters are ignored. Enable activation via listener.socket_activation
// in the yaml instead. Relies on the readStdinConfigData sync.Once having
// been consumed by TestConfigDashStdin (tests run in source order): the
// cached yaml has no listener section.
func TestSocketActivationConfigPrecedence(t *testing.T) {
	ap := SqlServerCmd{}.ArgParser()
	fs := filesys.EmptyInMemFS(t.TempDir())

	// --config - (stdin, no listener knob) + flag -> false: the yaml config
	// replaces the command line, the flag is ignored like every other flag.
	apr, err := cli.ParseArgs(ap, []string{"--config", "-", "--socket-activation"}, nil)
	require.NoError(t, err)
	cfg, err := getServerConfig(fs, apr, "", DoltServerConfigReader{})
	require.NoError(t, err)
	require.False(t, cfg.SocketActivation(), "flag must be ignored when --config is given")

	// yaml knob alone -> true (the way to enable it with a config file).
	require.NoError(t, fs.WriteFile("knob.yaml", []byte("listener:\n  socket_activation: true\n"), 0644))
	apr, err = cli.ParseArgs(ap, []string{"--config", "knob.yaml"}, nil)
	require.NoError(t, err)
	cfg, err = getServerConfig(fs, apr, "", DoltServerConfigReader{})
	require.NoError(t, err)
	require.True(t, cfg.SocketActivation(), "yaml knob must enable it")

	// neither flag nor knob -> false.
	apr, err = cli.ParseArgs(ap, []string{"--config", "-"}, nil)
	require.NoError(t, err)
	cfg, err = getServerConfig(fs, apr, "", DoltServerConfigReader{})
	require.NoError(t, err)
	require.False(t, cfg.SocketActivation())
}
