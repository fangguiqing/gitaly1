package cloud

import (
	"context"
	"errors"
	"fmt"
	"gitlab.com/gitlab-org/gitaly/v16/internal/git"
	"gocloud.dev/blob"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
)

type HelperOptions struct {
	cloning   bool
	promisor  bool
	progress  bool
	verbosity int
}

type RemoteHelper struct {
	options        HelperOptions
	bucket         *blob.Bucket
	logWriter      io.Writer
	responseWriter io.Writer
}

func NewRemoteHelper(bucket *blob.Bucket, rw io.Writer, lw io.Writer) *RemoteHelper {
	return &RemoteHelper{
		options:        HelperOptions{},
		bucket:         bucket,
		logWriter:      lw,
		responseWriter: rw,
	}
}

// WriteLn: writes a line back to Git as part of the remote helper protocol.
// Messages written here must be valid remote helper responses to Git!
// We also mirror these via debug information both on Git's stderr as well as
// the remote helper's debug log.
func (r *RemoteHelper) WriteLn(s string) (err error) {
	// 1. send the formatted line back to Git:
	if _, err = r.responseWriter.Write([]byte(s + "\n")); err != nil {
		return err
	}

	debugMessage := fmt.Sprintf("> %s\n", s)

	// 2. send debug output to Git via stderr so Git will display this on it's stdout
	if _, err = os.Stderr.Write([]byte(debugMessage)); err != nil {
		return err
	}

	// 3. Also send debug to log
	if _, err = r.logWriter.Write([]byte(debugMessage)); err != nil {
		return err
	}
	return
}

var capabilities = []string{
	"fetch",
	"list",
	"option",
}

func (r *RemoteHelper) resolvePackfiles(ctx context.Context) ([]string, error) {
	iter := r.bucket.List(&blob.ListOptions{})

	result := make([]string, 0)
	for {
		obj, err := iter.Next(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			return result, err
		}
		result = append(result, obj.Key)
	}
	return result, nil
}

func (r *RemoteHelper) CapabilitiesCommand() (err error) {
	for _, cap := range capabilities {
		if err = r.WriteLn(cap); err != nil {
			return err
		}
	}
	return r.WriteLn("")
}

func (r *RemoteHelper) SetOption(option git.Option) (err error) {
	switch option.Name {
	case "cloning":
		r.options.cloning, err = strconv.ParseBool(option.Value)
	case "progress":
		r.options.progress, err = strconv.ParseBool(option.Value)
	case "from-promisor":
		r.options.promisor, err = strconv.ParseBool(option.Value)
	case "verbosity":
		r.options.verbosity, err = strconv.Atoi(option.Value)
	default:
		err = fmt.Errorf("unsupported option %q", option.Name)
	}
	return
}

func (r *RemoteHelper) ListCommand(ctx context.Context, listRequest git.ListRequest) error {
	// For promisor remotes, we don't need to give any results here.
	return r.WriteLn("")
}

func (r *RemoteHelper) download(ctx context.Context, source string, destination string) (err error) {
	debugMessage := fmt.Sprintf("Copying %s to %s\n", source, destination)
	_, err = r.logWriter.Write([]byte(debugMessage))
	if err != nil {
		return err
	}

	lockFilePath := destination + ".lock"

	var lockFile *os.File
	if lockFile, err = os.OpenFile(lockFilePath, os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_SYNC, 0644); err != nil {
		return err
	}

	defer func() {
		// TODO: this could be made more robust by handling signals as well
		lockFile.Close()
		syscall.Unlink(lockFilePath)
	}()

	err = r.bucket.Download(ctx, source, lockFile, nil)
	if err != nil {
		return err
	}

	if err = os.Rename(lockFilePath, destination); err != nil {
		return err
	}

	return nil
}

func (r *RemoteHelper) FetchCommand(ctx context.Context, fetchRequest git.FetchRequest) (*git.FetchResponse, error) {
	if !r.options.promisor {
		return nil, errors.New("the offloading remote helper only supports fetching from promisor remotes")
	}

	packs, err := r.resolvePackfiles(ctx)
	if err != nil {
		return nil, err
	}

	_, _ = r.logWriter.Write([]byte(fmt.Sprintf("Fetched packs %s\n", strings.Join(packs, ", "))))

	destDir, exists := os.LookupEnv("GIT_ALTERNATE_OBJECT_DIRECTORIES")
	if !exists {
		panic("GIT_ALTERNATE_OBJECT_DIRECTORIES environment variable not set")
	}

	// Need to download into the pack sub-directory of the object dir.
	destDir = path.Join(destDir, "pack")
	err = os.MkdirAll(destDir, 0755)
	if err != nil {
		return nil, err
	}

	for _, f := range packs {
		source := f
		destination := path.Join(destDir, path.Base(f))
		err := r.download(ctx, source, destination)
		if err != nil {
			return nil, err
		}

	}
	return nil, nil
}

func (r *RemoteHelper) PushCommand(ctx context.Context, pushRequest git.PushRequest) (*git.PushResponse, error) {
	return nil, errors.New("PushCommand not implemented for offloading")
}

func (r *RemoteHelper) ImportCommand(ctx context.Context, importRequest git.ImportRequest) (*git.ImportResponse, error) {
	return nil, errors.New("ImportCommand not implemented for offloading")
}

func (r *RemoteHelper) ExportCommand(ctx context.Context, exportRequest git.ExportRequest) (*git.ExportResponse, error) {
	return nil, errors.New("ExportCommand not implemented for offloading")
}

var _ git.RemoteHelper = (*RemoteHelper)(nil)
