package gitpipe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"gitlab.com/gitlab-org/gitaly/v14/internal/git/catfile"
)

// CatfileObjectResult is a result for the CatfileObject pipeline step.
type CatfileObjectResult struct {
	// err is an error which occurred during execution of the pipeline.
	err error

	// ObjectName is the object name as received from the revlistResultChan.
	ObjectName []byte
	// ObjectInfo is the object info of the object.
	ObjectInfo *catfile.ObjectInfo
	// obbjectReader is the reader for the raw object data. The reader must always be consumed
	// by the caller.
	ObjectReader io.Reader
}

// CatfileObject processes catfileInfoResults from the given channel and reads associated objects
// into memory via `git cat-file --batch`. The returned channel will contain all processed objects.
// Any error received via the channel or encountered in this step will cause the pipeline to fail.
// Context cancellation will gracefully halt the pipeline. The returned object readers must always
// be fully consumed by the caller.
func CatfileObject(
	ctx context.Context,
	catfileProcess catfile.Batch,
	it CatfileInfoIterator,
) CatfileObjectIterator {
	requestChan := make(chan *CatfileInfoResult)
	go func() {
		defer close(requestChan)

		for it.Next() {
			catfileInfoResult := it.Result()

			if err := catfileProcess.Request(ctx, catfileInfoResult.ObjectInfo.Oid.Revision()); err != nil {
				sendCatfileInfoResult(ctx, requestChan, &CatfileInfoResult{
					err: fmt.Errorf("requesting object: %w", err),
				})
				return
			}

			if isDone := sendCatfileInfoResult(ctx, requestChan, &CatfileInfoResult{
				ObjectInfo: catfileInfoResult.ObjectInfo,
			}); isDone {
				return
			}
		}

		if err := it.Err(); err != nil {
			sendCatfileInfoResult(ctx, requestChan, &CatfileInfoResult{err: err})
			return
		}
	}()

	it = &catfileInfoIterator{
		ch: requestChan,
	}

	resultChan := make(chan *CatfileObjectResult)
	go func() {
		defer close(resultChan)

		var objectReader *signallingReader

		for it.Next() {
			catfileInfoResult := it.Result()

			// We mustn't try to read another object before reading the previous object
			// has concluded. Given that this is not under our control but under the
			// control of the caller, we thus have to wait until the blocking reader has
			// reached EOF.
			if objectReader != nil {
				select {
				case <-objectReader.doneCh:
				case <-ctx.Done():
					return
				}
			}

			object, err := catfileProcess.Read(ctx)
			if err != nil {
				sendCatfileObjectResult(ctx, resultChan, &CatfileObjectResult{
					err: fmt.Errorf("reading object: %w", err),
				})
				return
			}

			objectReader = &signallingReader{
				reader: object,
				doneCh: make(chan interface{}),
			}

			if isDone := sendCatfileObjectResult(ctx, resultChan, &CatfileObjectResult{
				ObjectName:   catfileInfoResult.ObjectName,
				ObjectInfo:   catfileInfoResult.ObjectInfo,
				ObjectReader: objectReader,
			}); isDone {
				return
			}
		}

		if err := it.Err(); err != nil {
			sendCatfileObjectResult(ctx, resultChan, &CatfileObjectResult{err: err})
			return
		}
	}()

	return &catfileObjectIterator{
		ch: resultChan,
	}
}

type signallingReader struct {
	reader    io.Reader
	doneCh    chan interface{}
	closeOnce sync.Once
}

func (r *signallingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if errors.Is(err, io.EOF) {
		r.closeOnce.Do(func() {
			close(r.doneCh)
		})
	}
	return n, err
}

func sendCatfileObjectResult(ctx context.Context, ch chan<- *CatfileObjectResult, result *CatfileObjectResult) bool {
	// In case the context has been cancelled, we have a race between observing
	// an error from the killed Git process and observing the context
	// cancellation itself. But if we end up here because of cancellation of the
	// Git process, we don't want to pass that one down the pipeline but instead
	// just stop the pipeline gracefully. We thus have this check here up front
	// to error messages from the Git process.
	select {
	case <-ctx.Done():
		return true
	default:
	}

	select {
	case ch <- result:
		return false
	case <-ctx.Done():
		return true
	}
}
