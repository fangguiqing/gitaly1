package main

import (
	"context"
	"errors"
	"fmt"
	"gitlab.com/gitlab-org/gitaly/v16/cmd/git-remote-gloffloading/cloud"
	api "gitlab.com/gitlab-org/gitaly/v16/internal/git"
	git_remote_helper "gitlab.com/gitlab-org/gitaly/v16/internal/git/remote_helper"
	"gocloud.dev/blob"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	_ "gocloud.dev/blob/azureblob" // register Azure driver
	_ "gocloud.dev/blob/fileblob"  // register file driver
	_ "gocloud.dev/blob/gcsblob"   // register Google Cloud driver
	_ "gocloud.dev/blob/memblob"   // register in-memory driver
	_ "gocloud.dev/blob/s3blob"
)

const logFilePath = "/tmp/git-remote-gloffloading.log"

var logFile *os.File

func init() {
	syscall.Truncate(logFilePath, 0)
	var err error
	logFile, err = os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Fatal(err)
	}

	log.SetOutput(logFile)
	log.SetFlags(log.LstdFlags | log.Lshortfile | log.Ltime)
}

func parseRemoteArgs(args []string) (remoteRepoUrl string, remoteName string) {
	if len(args) == 1 {
		remoteRepoUrl = args[0]

	} else if len(args) == 2 {
		remoteName = args[0]
		log.Println("Remote Name is %s", remoteName)
		remoteRepoUrl = args[1]
	} else {
		log.Fatalf("Invalid argument number. User 1 or 2 arguments.")
	}
	log.Println("remoteRepoUrl: ", remoteRepoUrl)
	log.Println("remoteName: ", remoteName)
	return remoteRepoUrl, remoteName
}

func main() {
	defer logFile.Close()

	for _, e := range os.Environ() {
		log.Println("Environment: ", e)
	}
	log.Println("GIT_DIR: ", os.Getenv("GIT_DIR"))
	log.Println("os.Args: ", os.Args)

	gitDir := os.Getenv("GIT_DIR")
	if gitDir == "" {
		log.Fatal("GIT_DIR is empty")
	}
	log.Println("GIT_DIR=%s", gitDir)

	bucketName := os.Getenv("OFFLOADING_POC_BUCKET")
	if len(bucketName) == 0 {
		bucketName = "offloading"
	}
	log.Println("bucketName=%s", bucketName)

	// repoPath is the repo path on the bucket
	repoPath := os.Getenv("OFFLOADING_POC_REPOPATH")
	if len(repoPath) == 0 {
		// TODO: The @cluster stuff is in the git config, under key remote.offload.url
		log.Println("OFFLOADING_POC_REPOPATH is empty, set to default: @cluster/repositories/c8/37/57")
		repoPath = "" // TODO: what is this supposed to be?
	}

	remoteRepoUrl, remoteName := parseRemoteArgs(os.Args[1:])
	log.Println(fmt.Sprintf("Using %s %s", remoteRepoUrl, remoteName))

	repoName := filepath.Base(remoteRepoUrl)
	if repoName == "" {
		log.Fatal("Repo name cannot be empty.")
	}
	log.Println(fmt.Sprintf("Using repoName %s", repoName))

	bg := context.Background()
	signal.NotifyContext(bg, syscall.SIGINT, syscall.SIGABRT, syscall.SIGTERM)
	tctx, cancel := context.WithTimeout(bg, 300*time.Second)

	defer cancel()

	// TODO: figure out real ENV to allow connection to the bucket.
	os.Setenv("AWS_ACCESS_KEY_ID", "minio")
	os.Setenv("AWS_SECRET_ACCESS_KEY", "gdk-minio")

	// TODO: the query parameters are only for the minio afaik.
	queryParams := "awssdk=v2&disable_https=true&use_path_style=true&region=gdk&endpoint=http%3A%2F%2F127.0.0.1%3A9000"

	bucket, err := blob.OpenBucket(tctx, "s3://"+bucketName+"?"+queryParams)
	if err != nil {
		log.Panic(err)
	}
	log.Println("Opened bucket %s", bucketName)

	/*
		// To make sure all bucket operations are scoped to the given repo
		// we wrap the bucket in the prefixed bucket.
		bucketPrefix := remoteRepoUrl
		os.Setenv("BUCKET_PREFIX", bucketPrefix)
		log.Println("Using BUCKET_PREFIX=%s", bucketPrefix)
		bucket = blob.PrefixedBucket(bucket, bucketPrefix)

	*/
	defer bucket.Close()

	remoteHelper := cloud.NewRemoteHelper(bucket, os.Stdout, logFile)
	if remoteHelper == nil {
		log.Fatal("Failed to create remote helper")
	}

	commandParser := git_remote_helper.NewCommandParser(os.Stdin)
	for {
		request, parseErr := commandParser.NextRequest()
		if request == nil && parseErr == nil {
			break
		}

		if parseErr != nil {
			if errors.Is(parseErr, io.EOF) {
				break
			} else {
				log.Fatal(parseErr)
			}
		}

		switch request.(type) {

		case *api.CapabilitiesRequest:
			if err := remoteHelper.CapabilitiesCommand(); err != nil {
				log.Fatal(err)
			}

		case *api.Option:
			option := request.(*api.Option)
			err := remoteHelper.SetOption(*option)

			switch {
			case err == nil:
				remoteHelper.WriteLn("ok")
			case errors.Is(err, api.OptionUnsupportedError{}):
				remoteHelper.WriteLn("unsupported")
			default:
				remoteHelper.WriteLn("unsupported")
			}

		case *api.ListRequest:
			listRequest := request.(*api.ListRequest)
			if err := remoteHelper.ListCommand(tctx, *listRequest); err != nil {
				log.Fatal(err)
			}

		case *api.FetchRequest:
			fetchRequest := request.(*api.FetchRequest)
			if _, err := remoteHelper.FetchCommand(tctx, *fetchRequest); err != nil {
				log.Fatal(err)
			}
			remoteHelper.WriteLn("")

		case *api.PushRequest:
			pushRequest := request.(*api.PushRequest)
			pushResponse, err := remoteHelper.PushCommand(tctx, *pushRequest)
			if err != nil {
				log.Fatal(err)
			}

			for target, err := range pushResponse.Results {
				var message string
				switch {
				case err == nil:
					message = fmt.Sprintf("ok %s", target)
				default:
					message = fmt.Sprintf("error %s %s", target, err.Error())
				}
				remoteHelper.WriteLn(message)
			}
			remoteHelper.WriteLn("")

		case *api.ImportRequest:
			importRequest := request.(*api.ImportRequest)
			if _, err := remoteHelper.ImportCommand(tctx, *importRequest); err != nil {
				log.Fatal(err)
			}

		case *api.ExportRequest:
			exportRequest := request.(*api.ExportRequest)
			if _, err := remoteHelper.ExportCommand(tctx, *exportRequest); err != nil {
				log.Fatal(err)
			}

		default:
			log.Fatal(fmt.Errorf("unknown request: %v", request))
		}
	}
	log.Println("K bye")
}
