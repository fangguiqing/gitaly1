package cloud

import (
	"context"
	"errors"
	"fmt"
	"gitlab.com/gitlab-org/gitaly/v16/internal/git"
	"gocloud.dev/blob"
	"io"
	"log"
	"math/rand"
	"os"
	"os/signal"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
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
	for _, capability := range capabilities {
		if err = r.WriteLn(capability); err != nil {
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

func randSleepBetweenMS(a, b int) {
	if a < 0 || b < 0 {
		return
	}

	if b < a {
		a, b = b, a
	}

	ms := a + rand.Intn(b-a)
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

func (r *RemoteHelper) download(ctx context.Context, source string, destination string) (err error) {
	var lockFile *os.File
	var lockFileErr error

	lockFilePath := destination + ".lock"

	timeout := time.After(60 * time.Second) // TODO: make this a flag or env variable.
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGABRT)
	defer signal.Stop(sigChan)

	go func(lockFilePath string, lockFile **os.File) {
		s := <-sigChan
		log.Println("Received signal:", s)
		if *lockFile != nil {
			log.Println("Unlinking lock:", lockFilePath)
			if removeErr := os.Remove(lockFilePath); removeErr != nil {
				log.Println("Error removing lock file:", removeErr)
			}
		}
	}(lockFilePath, &lockFile)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout:
			return errors.New("timed out waiting for lock")
		default:
			lockFile, lockFileErr = os.OpenFile(lockFilePath, os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_SYNC, 0644)
			if lockFileErr == nil {
				defer func() {
					lockFile.Close()
					syscall.Unlink(lockFilePath)
				}()
				break
			} else if os.IsExist(lockFileErr) {
				randSleepBetweenMS(10, 20)
				continue
			} else {
				return lockFileErr
			}
		}

		if _, statErr := os.Stat(destination); statErr == nil {
			// TODO: consider comparing cksums to verify the files are the same.
			log.Println("Already downloaded ", destination, " skipping download.")
			return nil
		}

		if err = r.bucket.Download(ctx, source, lockFile, nil); err != nil {
			return err
		}

		if err = os.Rename(lockFilePath, destination); err != nil {
			return err
		}

		return nil
	}
}

func getAlternateObjectDir(envvar string) (string, error) {
	paths := strings.Split(envvar, ":")
	for _, path := range paths {
		if strings.Contains(path, "offloading") {
			info, err := os.Stat(path)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", fmt.Errorf("%s is not a directory", path)
			}
			return path, nil
		}
	}
	return "", fmt.Errorf("no alternate objects found in environment variable %s", envvar)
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

	alternateObjectDirEnvVar, exists := os.LookupEnv("GIT_ALTERNATE_OBJECT_DIRECTORIES")
	log.Println("alternateObjectDir:", alternateObjectDirEnvVar)
	if !exists {
		panic("GIT_ALTERNATE_OBJECT_DIRECTORIES environment variable not set")
	}
	alternateObjectDir, e := getAlternateObjectDir(alternateObjectDirEnvVar)
	if e != nil {
		return nil, e
	}
	alternateObjectDir = path.Join(alternateObjectDir, "pack")

	for _, f := range packs {
		source := f
		destination := path.Join(alternateObjectDir, path.Base(f))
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
