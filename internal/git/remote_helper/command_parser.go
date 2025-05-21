package remote_helper

import (
	"bufio"
	"errors"
	"fmt"
	api "gitlab.com/gitlab-org/gitaly/v16/internal/git"
	"io"
	"log"
	"os"
	"regexp"
	"strings"
)

var optionCommandRE *regexp.Regexp
var fetchCommandRE *regexp.Regexp
var pushCommandRE *regexp.Regexp
var importCommandRE *regexp.Regexp

func init() {
	optionCommandRE = regexp.MustCompile("^option (?P<name>cloning|depth|filter|followtags|from-promisor|progress|verbosity) (?P<value>true|false|[0-9]+|(blob|object|tree|sparse):.*)$")
	fetchCommandRE = regexp.MustCompile("^fetch (?P<hash>[a-f0-9]+) (?P<ref>.+)$")
	pushCommandRE = regexp.MustCompile("^push [+]?(?P<src>[^:]+):(?P<dst>[^:]+)$")
	importCommandRE = regexp.MustCompile("^import (?P<name>.*)$")
}

type CommandParser struct {
	scanner *bufio.Scanner
}

func (cp *CommandParser) scan() bool {
	return cp.scanner.Scan()
}

func (cp *CommandParser) nextLine() string {
	line := cp.scanner.Text()
	message := fmt.Sprintf("< %s", line)
	log.Println(message)
	os.Stderr.WriteString(message + "\n")
	return line
}

// See https://git-scm.com/docs/gitremote-helpers for more information.
func (cp *CommandParser) NextRequest() (any, error) {
	for cp.scan() {
		line := cp.nextLine()
		switch {
		case line == "" || line == "\n":
			return nil, io.EOF

		case strings.HasPrefix(line, "capabilities"):
			return &api.CapabilitiesRequest{}, nil

		case strings.HasPrefix(line, "list"):
			return &api.ListRequest{ForPush: strings.Contains(line, "for-push")}, nil

		case strings.HasPrefix(line, "option"):
			return parseOptionCommand(line)

		case strings.HasPrefix(line, "fetch"):
			return cp.buildFetchRequest(line)

		case strings.HasPrefix(line, "push"):
			return cp.buildPushRequest(line)

		case strings.HasPrefix(line, "import"):
			return cp.buildImportRequest(line)

		case strings.HasPrefix(line, "export"):
			return &api.ExportRequest{}, nil

		default:
			return nil, errors.New(fmt.Sprintf("Unknown command: %s", line))
		}
	}

	// reached end of input
	return nil, nil
}

func (cp *CommandParser) buildImportRequest(initialLine string) (*api.ImportRequest, error) {
	name, err := parseImportCommand(initialLine)
	if err != nil {
		return nil, err
	}
	importRequest := &api.ImportRequest{
		Names: []string{name},
	}

	for cp.scanner.Scan() {
		line := cp.nextLine()
		switch {
		case line == "" || line == "\n":
			return importRequest, nil

		case strings.HasPrefix(line, "import"):
			name, err := parseImportCommand(line)
			if err != nil {
				return nil, err
			}
			importRequest.Names = append(importRequest.Names, name)

		default:
			return nil, errors.New(fmt.Sprintf("Unknown import command: %s", line))
		}
	}

	// Should never get here, so let's report an error if we do
	return nil, errors.New(fmt.Sprintf("Failed to parse bulk import command: %s", initialLine))
}

func (cp *CommandParser) buildFetchRequest(initialLine string) (*api.FetchRequest, error) {
	fc, err := parseFetchCommand(initialLine)
	if err != nil {
		return nil, err
	}
	fetchRequest := api.NewFetchRequest(*fc)

	for cp.scanner.Scan() {
		line := cp.nextLine()
		switch {
		case line == "" || line == "\n":
			return fetchRequest, nil
		case strings.HasPrefix(line, "fetch"):
			fc, err := parseFetchCommand(line)
			if err != nil {
				return nil, err
			}
			fetchRequest.AddFetchCommand(*fc)
		default:
			return nil, errors.New(fmt.Sprintf("Failed to parse fetch command: %s", line))
		}
	}

	// Should never get here, so let's report an error if we do
	return nil, errors.New(fmt.Sprintf("Failed to parse bulk fetch command: %s", initialLine))
}

func (cp *CommandParser) buildPushRequest(initialLine string) (*api.PushRequest, error) {
	pc, err := parsePushCommand(initialLine)
	if err != nil {
		return nil, err
	}
	pushRequest := api.NewPushRequest(*pc)
	for cp.scanner.Scan() {
		line := cp.nextLine()
		switch {
		case line == "" || line == "\n":
			return pushRequest, nil
		case strings.HasPrefix(line, "push"):
			pc, err := parsePushCommand(line)
			if err != nil {
				return nil, err
			}
			pushRequest.AddPushCommand(*pc)
		case strings.HasPrefix(line, "option"):
			option, err := parseOptionCommand(line)
			if err != nil {
				return nil, err
			}
			pushRequest.AddOption(*option)
		default:
			return nil, errors.New(fmt.Sprintf("Unknown push command: %s", line))
		}
	}

	// Should never get here, so let's report an error if we do
	return nil, errors.New(fmt.Sprintf("Failed to parse bulk push command: %s", initialLine))
}

func parseOptionCommand(command string) (option *api.Option, err error) {
	matches := optionCommandRE.FindStringSubmatch(command)
	if matches == nil {
		return nil, errors.New(fmt.Sprintf("Failed to parse option command: %s", command))
	}

	return &api.Option{matches[optionCommandRE.SubexpIndex("name")], matches[optionCommandRE.SubexpIndex("value")]}, nil
}

func parsePushCommand(command string) (pushCommand *api.PushCommand, err error) {
	matches := pushCommandRE.FindStringSubmatch(command)
	if matches == nil {
		return nil, errors.New(fmt.Sprintf("Failed to parse push command: %s", command))
	}
	return &api.PushCommand{
		Source:      matches[pushCommandRE.SubexpIndex("src")],
		Destination: matches[pushCommandRE.SubexpIndex("dst")],
		Force:       strings.Contains(command, `+`),
	}, nil
}

func parseFetchCommand(command string) (fetchCommand *api.FetchCommand, err error) {
	matches := fetchCommandRE.FindStringSubmatch(command)
	if matches == nil {
		return nil, errors.New(fmt.Sprintf("Failed to parse fetch command: %s", command))
	}
	return &api.FetchCommand{
		Hash: matches[fetchCommandRE.SubexpIndex("hash")],
		Name: matches[fetchCommandRE.SubexpIndex("ref")],
	}, nil
}

func parseImportCommand(command string) (string, error) {
	matches := importCommandRE.FindStringSubmatch(command)
	if matches == nil {
		return "", errors.New(fmt.Sprintf("Failed to parse import command: %s", command))
	}
	return matches[importCommandRE.SubexpIndex("name")], nil
}

func NewCommandParser(r io.Reader) *CommandParser {
	return &CommandParser{
		scanner: bufio.NewScanner(r),
	}
}
