package git

import (
	"context"
)

// See https://git-scm.com/docs/gitremote-helpers for context.
//
// The basic idea here is to convert the text protocol that
// Git uses into a set of structs (requests and responses)
// and use a parsing package to convert the low level text stream
// into these objects. This facilitates (a) re-use of the parsing
// logic, and (b) testing the parsing logic.

type CapabilitiesRequest struct {
}

type ListRequest struct {
	ForPush bool
}

type FetchCommand struct {
	Hash string
	Name string
}

type FetchRequest struct {
	Commands []FetchCommand
}

func (fetchRequest *FetchRequest) AddFetchCommand(fc FetchCommand) {
	fetchRequest.Commands = append(fetchRequest.Commands, fc)
}

func NewFetchRequest(fc FetchCommand) *FetchRequest {
	return &FetchRequest{Commands: []FetchCommand{fc}}
}

type FetchResponse struct {
}

type Option struct {
	Name  string
	Value string
}

type PushCommand struct {
	Source      string
	Destination string
	Force       bool
}

type PushRequest struct {
	Commands []PushCommand
	Options  []Option
}

func (p *PushRequest) AddPushCommand(command PushCommand) {
	p.Commands = append(p.Commands, command)
}

func (p *PushRequest) AddOption(option Option) {
	p.Options = append(p.Options, option)
}

func NewPushRequest(pc PushCommand) *PushRequest {
	return &PushRequest{
		Options:  []Option{},
		Commands: []PushCommand{pc}}
}

type PushResponse struct {
	Results map[string]error
}

func NewPushResponse() *PushResponse {
	return &PushResponse{
		Results: make(map[string]error),
	}
}

type ImportRequest struct {
	Names []string
}

type ImportResponse struct {
}

type ExportRequest struct {
}

type ExportResponse struct {
}

type OptionUnsupportedError struct {
	string
}

func NewOptionUnsupportedError(s string) error {
	return &OptionUnsupportedError{s}
}

func (e OptionUnsupportedError) Error() string {
	return e.string
}

type RemoteHelper interface {
	CapabilitiesCommand() error
	SetOption(option Option) error

	ListCommand(ctx context.Context, listRequest ListRequest) error
	FetchCommand(ctx context.Context, fetchRequest FetchRequest) (*FetchResponse, error)
	PushCommand(ctx context.Context, pushRequest PushRequest) (*PushResponse, error)
	ImportCommand(ctx context.Context, importRequest ImportRequest) (*ImportResponse, error)
	ExportCommand(ctx context.Context, exportRequest ExportRequest) (*ExportResponse, error)
}

