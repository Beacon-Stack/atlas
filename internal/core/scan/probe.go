package scan

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/beacon-stack/atlas/internal/core/mediaprobe"
	"github.com/beacon-stack/atlas/internal/core/sources"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

// Prober reads what a media file contains. *mediaprobe.Prober is one.
type Prober interface {
	Available() bool
	Probe(ctx context.Context, path string) (mediaprobe.Result, []byte, error)
}

// failedRetryAfter is how long a file that could not be read is left
// alone before it is tried again. A file that changes is tried at once.
const failedRetryAfter = 7 * 24 * time.Hour

// maxRawBytes caps the ffprobe output kept per file.
const maxRawBytes = 1 << 20

// SetProber turns on the track-details stage, with this many files read
// at a time. Call it before Run.
func (s *Scanner) SetProber(p Prober, workers int) {
	if workers < 1 {
		workers = 1
	}
	s.prober, s.probeWorkers = p, workers
}

type probed struct {
	id, path string
	res      mediaprobe.Result
	raw      []byte
	err      error
}

// probeLibrary reads every video of a library that has not been read
// since it last changed. It returns how many were read and how many
// could not be.
//
// A file is recorded as unreadable only when the library folder is still
// there and so is the file: a share that went offline makes every file
// unreadable, and that says nothing about the files.
func (s *Scanner) probeLibrary(ctx context.Context, lib dbgen.Library) (ok, failed int, err error) {
	if reach := s.checker.Check(lib.RootPath); reach.State != sources.StateOK {
		return 0, 0, nil // the walk has already said why
	}
	retryBefore := s.now().Add(-failedRetryAfter).UTC().Format(time.RFC3339)
	todo, err := s.q.ListFilesToProbe(ctx, dbgen.ListFilesToProbeParams{LibraryID: lib.ID, RetryBefore: &retryBefore})
	if err != nil || len(todo) == 0 {
		return 0, 0, err
	}

	status := Status{LibraryID: lib.ID, Running: true, Stage: StageDetails, ProbeTotal: len(todo)}
	s.setStatus(status)
	defer s.setStatus(Status{LibraryID: lib.ID})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan dbgen.ListFilesToProbeRow)
	results := make(chan probed)
	var wg sync.WaitGroup
	for range s.probeWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				began := time.Now()
				res, raw, err := s.prober.Probe(ctx, j.Path)
				if ctx.Err() == nil {
					s.metrics.probe(time.Since(began))
				}
				results <- probed{id: j.ID, path: j.Path, res: res, raw: raw, err: err}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, j := range todo {
			select {
			case jobs <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	// This goroutine alone writes: the database has one connection.
	var stopErr error
	for r := range results {
		if stopErr != nil || ctx.Err() != nil {
			continue // drain
		}
		if r.err != nil {
			if reach := s.checker.Check(lib.RootPath); reach.State != sources.StateOK {
				stopErr = fmt.Errorf("the library folder stopped answering: %s", reach.Detail)
				cancel()
				continue
			}
			if _, statErr := os.Lstat(r.path); statErr != nil {
				continue // gone since the walk; the next walk deals with it
			}
		}
		if err := s.storeProbe(ctx, r); err != nil {
			stopErr = err
			cancel()
			continue
		}
		if r.err != nil {
			failed++
		} else {
			ok++
		}
		status.ProbeDone = ok + failed
		s.setStatus(status)
	}
	return ok, failed, stopErr
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// storeProbe replaces what is known about one file's contents. A failed
// read clears the old details: they described a different file.
func (s *Scanner) storeProbe(ctx context.Context, r probed) error {
	now := s.now().UTC().Format(time.RFC3339)
	p := dbgen.SetFileProbeParams{ID: r.id, State: "ok", ProbedAt: &now}
	if r.err != nil {
		p.State, p.Error = "failed", r.err.Error()
		r.res, r.raw = mediaprobe.Result{}, nil
	} else {
		sum := r.res.Summary()
		p.Container, p.DurationMs, p.Bitrate, p.ChapterCount = r.res.Container, r.res.DurationMs, r.res.Bitrate, int64(r.res.Chapters)
		p.VideoCodec, p.Width, p.Height, p.Resolution = sum.VideoCodec, int64(sum.Width), int64(sum.Height), sum.Resolution
		p.Hdr, p.BitDepth, p.Fps = sum.HDR, int64(sum.BitDepth), sum.FPS
		p.AudioCodec, p.AudioProfile, p.AudioChannels, p.Atmos = sum.AudioCodec, sum.AudioProfile, int64(sum.AudioChannels), b2i(sum.Atmos)
		p.AudioLangs, p.SubtitleLangs = strings.Join(sum.AudioLangs, ","), strings.Join(sum.SubtitleLangs, ",")
		p.AudioCount, p.SubtitleCount = int64(sum.AudioCount), int64(sum.SubtitleCount)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if err := q.SetFileProbe(ctx, p); err != nil {
		return err
	}
	if err := q.DeleteStreamsByFile(ctx, r.id); err != nil {
		return err
	}
	for _, st := range r.res.Streams {
		if err := q.InsertStream(ctx, dbgen.InsertStreamParams{
			FileID: r.id, Idx: int64(st.Index), Kind: st.Kind, Codec: st.Codec, Profile: st.Profile,
			Language: st.Language, Title: st.Title, IsDefault: b2i(st.Default), Forced: b2i(st.Forced),
			HearingImpaired: b2i(st.HearingImpaired), Commentary: b2i(st.Commentary), Bitrate: st.Bitrate,
			Width: int64(st.Width), Height: int64(st.Height), Fps: st.FPS, BitDepth: int64(st.BitDepth),
			Hdr: st.HDR, DvProfile: int64(st.DVProfile), Channels: int64(st.Channels),
			ChannelLayout: st.ChannelLayout, Atmos: b2i(st.Atmos), TextBased: b2i(st.Text),
		}); err != nil {
			return err
		}
	}
	if len(r.raw) > 0 && len(r.raw) <= maxRawBytes {
		err = q.UpsertProbeRaw(ctx, dbgen.UpsertProbeRawParams{FileID: r.id, Json: string(r.raw)})
	} else {
		err = q.DeleteProbeRaw(ctx, r.id)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
