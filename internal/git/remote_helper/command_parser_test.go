package remote_helper

import (
	"bytes"
	api "gitlab.com/gitlab-org/gitaly/v16/internal/git"
	"io"
	"reflect"
	"testing"
)

func newReaderFrom(lines []string) io.Reader {
	var buf = &bytes.Buffer{}
	for _, line := range lines {
		buf.WriteString(line)
		buf.WriteString("\n")
	}
	return buf
}

func TestCommandParser_NextRequest_FetchRequest(t *testing.T) {

	tests := []struct {
		name         string
		linesFromGit []string
		want         *api.FetchRequest
		wantErr      bool
	}{
		{
			name: "basic functionality test",
			linesFromGit: []string{
				"fetch 192311198d3e98f92465dc45d9456f90eee385ce refs/head/main",
				"fetch 292311198d3e98f92465dc45d9456f90eee385ce refs/head/b1",
				"fetch 392311198d3e98f92465dc45d9456f90eee385ce refs/head/b2",
				"fetch 492311198d3e98f92465dc45d9456f90eee385ce refs/head/b3",
				"fetch 592311198d3e98f92465dc45d9456f90eee385ce refs/head/b4",
				"",
			},
			want: &api.FetchRequest{
				Commands: []api.FetchCommand{
					{
						Hash: "192311198d3e98f92465dc45d9456f90eee385ce",
						Name: "refs/head/main",
					},
					{
						Hash: "292311198d3e98f92465dc45d9456f90eee385ce",
						Name: "refs/head/b1",
					},
					{
						Hash: "392311198d3e98f92465dc45d9456f90eee385ce",
						Name: "refs/head/b2",
					},
					{
						Hash: "492311198d3e98f92465dc45d9456f90eee385ce",
						Name: "refs/head/b3",
					},
					{
						Hash: "592311198d3e98f92465dc45d9456f90eee385ce",
						Name: "refs/head/b4",
					},
				},
			},
		},
		{
			name: "fetch from promisor",
			linesFromGit: []string{
				"fetch 392311198d3e98f92465dc45d9456f90eee385ce 392311198d3e98f92465dc45d9456f90eee385ce",
				"fetch 6ce3d883e010528d0f6882ab1005327ff8130b4c 6ce3d883e010528d0f6882ab1005327ff8130b4c",
				"",
			},
			want: &api.FetchRequest{
				Commands: []api.FetchCommand{
					{
						Hash: "392311198d3e98f92465dc45d9456f90eee385ce",
						Name: "392311198d3e98f92465dc45d9456f90eee385ce",
					},
					{
						Hash: "6ce3d883e010528d0f6882ab1005327ff8130b4c",
						Name: "6ce3d883e010528d0f6882ab1005327ff8130b4c",
					},
				},
			},
			wantErr: false,
		},
		{
			name: "fetch command without a name fails to parse",
			linesFromGit: []string{
				"fetch 392311198d3e98f92465dc45d9456f90eee385ce",
				"",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "fetch command without a hash fails to parse",
			linesFromGit: []string{
				"fetch refs/head/main",
				"",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "fetch command error empty string",
			linesFromGit: []string{
				"fetch",
				"",
			},
			want:    nil,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandParser := NewCommandParser(newReaderFrom(tt.linesFromGit))
			got, err := commandParser.NextRequest()
			if (err != nil) != tt.wantErr {
				t.Errorf("building FetchRequest error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildFetchRequest() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommandParser_NextRequest_Option(t *testing.T) {
	tests := []struct {
		name         string
		linesFromGit []string
		want         *api.Option
		wantErr      bool
	}{
		{
			name: "option verbosity 4",
			linesFromGit: []string{
				"option verbosity 4",
			},
			want: &api.Option{
				Name:  "verbosity",
				Value: "4",
			},
			wantErr: false,
		},
		{
			name: "option from-promisor true",
			linesFromGit: []string{
				"option from-promisor true",
			},
			want: &api.Option{
				Name:  "from-promisor",
				Value: "true",
			},
			wantErr: false,
		},
		{
			name: "option filter blob:none",
			linesFromGit: []string{
				"option filter blob:none",
			},
			want: &api.Option{
				Name:  "filter",
				Value: "blob:none",
			},
			wantErr: false,
		},
		{
			name: "option cloning true",
			linesFromGit: []string{
				"option cloning true",
			},
			want: &api.Option{
				Name:  "cloning",
				Value: "true",
			},
			wantErr: false,
		},
		{
			name: "option error no value",
			linesFromGit: []string{
				"option cloning",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "option error unsupported name",
			linesFromGit: []string{
				"option foobar",
			},
			want:    nil,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandParser := NewCommandParser(newReaderFrom(tt.linesFromGit))
			got, err := commandParser.NextRequest()
			if (err != nil) != tt.wantErr {
				t.Errorf("parse Option error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parse Option got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommandParser_NextRequest_ListRequest(t *testing.T) {
	tests := []struct {
		name         string
		linesFromGit []string
		want         *api.ListRequest
		wantErr      bool
	}{
		{
			name: "list request without for-push",
			linesFromGit: []string{
				"list",
			},
			want: &api.ListRequest{
				ForPush: false,
			},
			wantErr: false,
		},
		{
			name: "list request with for-push",
			linesFromGit: []string{
				"list for-push",
			},
			want: &api.ListRequest{
				ForPush: true,
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandParser := NewCommandParser(newReaderFrom(tt.linesFromGit))
			got, err := commandParser.NextRequest()
			if (err != nil) != tt.wantErr {
				t.Errorf("parse ImportRequest error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parse ImportRequest got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommandParser_NextRequest_UnrecognizedCommand(t *testing.T) {
	tests := []struct {
		name         string
		linesFromGit []string
	}{
		{
			name: "unrecognized command",
			linesFromGit: []string{
				"not_a_command foo bar",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandParser := NewCommandParser(newReaderFrom(tt.linesFromGit))
			got, err := commandParser.NextRequest()
			if err == nil {
				t.Errorf("expected error, got value %v", got)
				return
			}
		})
	}
}

func TestCommandParser_NextRequest_ImportRequest(t *testing.T) {
	tests := []struct {
		name         string
		linesFromGit []string
		want         *api.ImportRequest
		wantErr      bool
	}{
		{
			name: "basic functionality test",
			linesFromGit: []string{
				"import refs/head/main",
				"import refs/head/b1",
				"",
			},
			want: &api.ImportRequest{
				Names: []string{
					"refs/head/main",
					"refs/head/b1",
				},
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandParser := NewCommandParser(newReaderFrom(tt.linesFromGit))
			got, err := commandParser.NextRequest()
			if (err != nil) != tt.wantErr {
				t.Errorf("parse ImportRequest error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parse ImportRequest got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommandParser_NextRequest_PushRequest(t *testing.T) {
	tests := []struct {
		name         string
		linesFromGit []string
		want         *api.PushRequest
		wantErr      bool
	}{
		{
			name: "basic functionality test with force",
			linesFromGit: []string{
				"push refs/head/main:refs/head/main",
				"push +refs/head/src:refs/head/dst",
				"push HEAD:refs/head/dst",
				"",
			},
			want: &api.PushRequest{
				Commands: []api.PushCommand{
					{
						Source:      "refs/head/main",
						Destination: "refs/head/main",
						Force:       false,
					},
					{
						Source:      "refs/head/src",
						Destination: "refs/head/dst",
						Force:       true,
					},
					{
						Source:      "HEAD",
						Destination: "refs/head/dst",
						Force:       false,
					},
				},
				Options: []api.Option{},
			},
			wantErr: false,
		},
		{
			name: "push command with options at the end",
			linesFromGit: []string{
				"push refs/head/main:refs/head/main",
				"push +refs/head/src:refs/head/dst",
				"option verbosity 1",
				"option filter blob:none",
				"",
			},
			want: &api.PushRequest{
				Commands: []api.PushCommand{
					{
						Source:      "refs/head/main",
						Destination: "refs/head/main",
						Force:       false,
					},
					{
						Source:      "refs/head/src",
						Destination: "refs/head/dst",
						Force:       true,
					},
				},
				Options: []api.Option{
					{
						Name:  "verbosity",
						Value: "1",
					},
					{
						Name:  "filter",
						Value: "blob:none",
					},
				},
			},
			wantErr: false,
		},
		{
			name: "push command with options mixed between push commands",
			linesFromGit: []string{
				"push refs/head/main:refs/head/main",
				"option verbosity 1",
				"push +refs/head/src:refs/head/dst",
				"option filter blob:none",
				"",
			},
			want: &api.PushRequest{
				Commands: []api.PushCommand{
					{
						Source:      "refs/head/main",
						Destination: "refs/head/main",
						Force:       false,
					},
					{
						Source:      "refs/head/src",
						Destination: "refs/head/dst",
						Force:       true,
					},
				},
				Options: []api.Option{
					{
						Name:  "verbosity",
						Value: "1",
					},
					{
						Name:  "filter",
						Value: "blob:none",
					},
				},
			},
			wantErr: false,
		},
		{
			name: "push command error missing destination",
			linesFromGit: []string{
				"push refs/head/main:",
				"push +refs/head/src:refs/head/dst",
				"option verbosity 1",
				"option filter blob:none",
				"",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "push command error missing source",
			linesFromGit: []string{
				"push :refs/head/main",
				"push +refs/head/src:refs/head/dst",
				"option verbosity 1",
				"option filter blob:none",
				"",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "push command error unrecognized extra command",
			linesFromGit: []string{
				"push :refs/head/main",
				"fetch aaa bbb",
				"option verbosity 1",
				"option filter blob:none",
				"",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "push command error unrecognized option",
			linesFromGit: []string{
				"push refs/head/main:refs/head/main",
				"option fakeoption 1",
				"option filter blob:none",
				"",
			},
			want:    nil,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandParser := NewCommandParser(newReaderFrom(tt.linesFromGit))
			got, err := commandParser.NextRequest()
			if (err != nil) != tt.wantErr {
				t.Errorf("PushRequest error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("PushRequest got = %v, want %v", got, tt.want)
			}
		})
	}
}
