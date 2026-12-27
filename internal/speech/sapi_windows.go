//go:build windows

package speech

import (
	"fmt"
	"log"
	"math"
	"runtime"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

const (
	speakAsync       = 1
	purgeBeforeSpeak = 2
	speakPlainText   = 16
)

type sapi struct {
	clip         mpegClip
	voice        *ole.IDispatch
	defaultVoice *ole.VARIANT
}

func runThread(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fn()
}

func newEngine() (engine, error) { return &sapi{}, nil }

// A recorded pronunciation only needs the multimedia device. Defer COM and
// SAPI voice initialization until there is text to speak on this worker.
func (s *sapi) initVoice() error {
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		// go-ole reports S_FALSE as an error even though COM initialized.
		if e, ok := err.(*ole.OleError); !ok || e.Code() != 1 {
			return fmt.Errorf("speech: initialize COM: %w", err)
		}
	}
	u, err := oleutil.CreateObject("SAPI.SpVoice")
	if err != nil {
		ole.CoUninitialize()
		return fmt.Errorf("speech: create SAPI voice: %w", err)
	}
	v, err := u.QueryInterface(ole.IID_IDispatch)
	u.Release()
	if err != nil {
		ole.CoUninitialize()
		return fmt.Errorf("speech: query SAPI voice: %w", err)
	}
	def, err := oleutil.GetProperty(v, "Voice")
	if err != nil {
		v.Release()
		ole.CoUninitialize()
		return fmt.Errorf("speech: get default voice: %w", err)
	}
	s.voice, s.defaultVoice = v, def
	return nil
}

func (s *sapi) speak(r *request) {
	if err := s.clip.close(); err != nil {
		r.reportError(err)
		return
	}
	if len(r.audio) != 0 {
		// MCI can fail to open a valid MP3 (error 266) while SAPI's COM
		// apartment is still initialized on this worker.
		s.releaseVoice()
		r.reportError(s.clip.play(r.audio))
		return
	}
	r.reportError(s.play(r.text, r.lang, r.options))
}

func (s *sapi) play(text, lang string, opts Options) error {
	if s.voice == nil {
		if err := s.initVoice(); err != nil {
			return err
		}
	}
	if err := s.call("", speakAsync|purgeBeforeSpeak|speakPlainText); err != nil {
		return err
	}
	token, err := s.selectVoice(lang, opts.Voice)
	if err != nil {
		return fmt.Errorf("speech: select voice: %w", err)
	}
	defer token.Clear()
	result, err := oleutil.PutPropertyRef(s.voice, "Voice", token.ToIDispatch())
	if result != nil {
		result.Clear()
	}
	if err != nil {
		return fmt.Errorf("speech: set voice: %w", err)
	}
	// SAPI exposes a relative integer scale, not a time multiplier.
	rate := 0
	if opts.Rate > 0 {
		rate = int(math.Round(5 * math.Log2(opts.Rate)))
	}
	result, err = oleutil.PutProperty(s.voice, "Rate", rate)
	if result != nil {
		result.Clear()
	}
	if err != nil {
		return fmt.Errorf("speech: set rate: %w", err)
	}
	return s.call(text, speakAsync|purgeBeforeSpeak|speakPlainText)
}

func (s *sapi) selectVoice(lang, id string) (*ole.VARIANT, error) {
	primary := primaryLanguage(lang)
	if primary != 0 || id != "" {
		voices, err := oleutil.CallMethod(s.voice, "GetVoices", "", "")
		if err != nil {
			return nil, err
		}
		defer voices.Clear()
		count, err := oleutil.GetProperty(voices.ToIDispatch(), "Count")
		if err != nil {
			return nil, err
		}
		n := int(count.Val)
		count.Clear()
		attributes := make([]string, n)
		for i := 0; i < n; i++ {
			token, err := oleutil.CallMethod(voices.ToIDispatch(), "Item", i)
			if err != nil {
				return nil, err
			}
			if id != "" && tokenID(token.ToIDispatch()) == id {
				return token, nil
			}
			attr, err := oleutil.CallMethod(token.ToIDispatch(), "GetAttribute", "Language")
			if err != nil {
				token.Clear()
				return nil, err
			}
			attributes[i] = attr.ToString()
			attr.Clear()
			token.Clear()
		}
		if index := voiceIndex(lang, attributes); index >= 0 {
			return oleutil.CallMethod(voices.ToIDispatch(), "Item", index)
		}
	}
	// The browser previously fell back to its default voice when no language
	// matched. Reset it explicitly so a preceding request cannot leak its voice.
	s.defaultVoice.ToIDispatch().AddRef()
	v := *s.defaultVoice
	return &v, nil
}

func (s *sapi) call(text string, flags int) error {
	result, err := oleutil.CallMethod(s.voice, "Speak", text, flags)
	if result != nil {
		result.Clear()
	}
	if err != nil {
		return fmt.Errorf("speech: speak: %w", err)
	}
	return nil
}

func (s *sapi) checkPlayback(reply chan<- playbackStatus) {
	reply <- s.playbackDone()
}

func (s *sapi) playbackDone() playbackStatus {
	if s.clip.alias != "" {
		mode, err := mci("status " + s.clip.alias + " mode")
		if err != nil {
			s.clip.close()
			return playbackStatus{err: err, clipFailed: true}
		}
		if mode != "stopped" {
			return playbackStatus{}
		}
	}
	if s.clip.path != "" {
		err := s.clip.close()
		return playbackStatus{finished: err == nil, err: err}
	}
	if s.voice == nil {
		return playbackStatus{finished: true}
	}
	// A zero timeout keeps the worker available to replace an active utterance.
	result, err := oleutil.CallMethod(s.voice, "WaitUntilDone", 0)
	if result != nil {
		defer result.Clear()
	}
	if err != nil {
		return playbackStatus{err: fmt.Errorf("speech: query playback completion: %w", err)}
	}
	if result == nil || result.VT != ole.VT_BOOL {
		return playbackStatus{err: fmt.Errorf("speech: unexpected playback completion result")}
	}
	return playbackStatus{finished: result.Value().(bool)}
}

func (s *sapi) stop() {
	if err := s.clip.close(); err != nil {
		log.Printf("speech: %v", err)
	}
	if s.voice != nil {
		_ = s.call("", speakAsync|purgeBeforeSpeak|speakPlainText)
	}
}

func (s *sapi) close() {
	s.stop()
	s.releaseVoice()
}

func (s *sapi) releaseVoice() {
	if s.voice == nil {
		return
	}
	s.defaultVoice.Clear()
	s.voice.Release()
	s.defaultVoice, s.voice = nil, nil
	ole.CoUninitialize()
}

func tokenID(token *ole.IDispatch) string {
	id, err := oleutil.GetProperty(token, "Id")
	if err != nil {
		return ""
	}
	defer id.Clear()
	return id.ToString()
}

func Voices() ([]Voice, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var s sapi
	if err := s.initVoice(); err != nil {
		return nil, err
	}
	defer s.releaseVoice()
	voices, err := oleutil.CallMethod(s.voice, "GetVoices", "", "")
	if err != nil {
		return nil, fmt.Errorf("list SAPI voices: %w", err)
	}
	defer voices.Clear()
	count, err := oleutil.GetProperty(voices.ToIDispatch(), "Count")
	if err != nil {
		return nil, fmt.Errorf("count SAPI voices: %w", err)
	}
	defer count.Clear()
	var result []Voice
	for i := range int(count.Val) {
		token, err := oleutil.CallMethod(voices.ToIDispatch(), "Item", i)
		if err != nil {
			continue
		}
		id := tokenID(token.ToIDispatch())
		name, err := oleutil.CallMethod(token.ToIDispatch(), "GetDescription", 0)
		if err == nil {
			if id != "" {
				voice := Voice{ID: id, Name: name.ToString()}
				if attr, err := oleutil.CallMethod(token.ToIDispatch(), "GetAttribute", "Language"); err == nil {
					voice.Lang = sapiVoiceLanguage(attr.ToString())
					attr.Clear()
				}
				result = append(result, voice)
			}
			name.Clear()
		}
		token.Clear()
	}
	return result, nil
}
