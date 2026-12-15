package ocr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sotto/internal/cloudsign"
	"sotto/internal/config"
	"sotto/internal/ocr/pipeline"
)

const formType = "application/x-www-form-urlencoded"

var cloudImageLimit = map[string]int{
	config.OCRBaidu:      4 << 20,
	config.OCRTencent:    10 << 20,
	config.OCRVolcengine: 8 << 20,
}

type rect struct{ X, Y, Width, Height float64 }

func (r rect) quad() pipeline.Quad {
	return pipeline.Quad{{X: r.X, Y: r.Y}, {X: r.X + r.Width, Y: r.Y}, {X: r.X + r.Width, Y: r.Y + r.Height}, {X: r.X, Y: r.Y + r.Height}}
}

// Mixing positioned and unpositioned lines can silently drop text during
// layout. Keep provider order for the whole response if any box is missing.
func (t *Text) addLine(text string, q pipeline.Quad, score *float64) {
	if strings.TrimSpace(text) == "" {
		return
	}
	line := pipeline.Line{Text: text, Quad: q}
	if !q.Valid() {
		t.PreserveLayout = true
	}
	if score != nil && *score >= 0 && *score <= 1 {
		line.Score = *score
		line.HasScore = true
	}
	t.Lines = append(t.Lines, line)
}

func baiduOCR(ctx context.Context, c Credentials, encoded string) (Text, error) {
	image := []byte(url.Values{"image": {encoded}, "probability": {"true"}}.Encode())
	if len(image) > cloudImageLimit[config.OCRBaidu] {
		return Text{}, pipeline.ErrLimit
	}
	const host = "https://aip.baidubce.com"
	auth := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.Access}, "client_secret": {c.Secret}}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := post(ctx, host+"/oauth/2.0/token", formType, []byte(auth.Encode()), nil, &token); err != nil {
		return Text{}, err
	}
	if token.AccessToken == "" {
		return Text{}, errAuth
	}
	var out struct {
		Code  int `json:"error_code"`
		Words []struct {
			Words       string
			Location    struct{ Left, Top, Width, Height float64 }
			Probability struct{ Average *float64 }
		} `json:"words_result"`
	}
	err := post(ctx, host+"/rest/2.0/ocr/v1/general?access_token="+url.QueryEscape(token.AccessToken), formType, image, nil, &out)
	if err != nil {
		return Text{}, err
	}
	switch out.Code {
	case 0:
		if out.Words == nil {
			return Text{}, errResponse
		}
	case 6, 100, 110, 111:
		return Text{}, errAuth
	case 17, 19:
		return Text{}, errQuota
	case 18:
		return Text{}, errRate
	case 216202:
		return Text{}, pipeline.ErrLimit
	default:
		return Text{}, errResponse
	}
	var t Text
	for _, w := range out.Words {
		l := w.Location
		t.addLine(w.Words, rect{l.Left, l.Top, l.Width, l.Height}.quad(), w.Probability.Average)
	}
	return t, nil
}

func tencentOCR(ctx context.Context, c Credentials, encoded string) (Text, error) {
	const host = "ocr.tencentcloudapi.com"
	const action = "GeneralBasicOCR"
	body, _ := json.Marshal(map[string]string{"ImageBase64": encoded, "LanguageType": "auto"})
	var out struct {
		Response struct {
			Error          *struct{ Code string }
			TextDetections []struct {
				DetectedText string
				Polygon      []pipeline.Point
				ItemPolygon  rect
				Confidence   *float64
			}
		}
	}
	err := post(ctx, "https://"+host+"/", "application/json; charset=utf-8", body, func(r *http.Request) {
		now := time.Now()
		r.Header.Set("X-TC-Action", action)
		r.Header.Set("X-TC-Version", "2018-11-19")
		r.Header.Set("X-TC-Timestamp", strconv.FormatInt(now.Unix(), 10))
		r.Header.Set("Authorization", cloudsign.TC3Authorization(c.Access, c.Secret, "ocr", host, action, body, now))
	}, &out)
	if err != nil {
		return Text{}, err
	}
	if e := out.Response.Error; e != nil {
		switch {
		case strings.HasPrefix(e.Code, "AuthFailure"), strings.HasPrefix(e.Code, "UnauthorizedOperation"):
			return Text{}, errAuth
		case strings.HasPrefix(e.Code, "RequestLimitExceeded"):
			return Text{}, errRate
		case strings.HasPrefix(e.Code, "LimitExceeded"), e.Code == "FailedOperation.ArrearsError":
			return Text{}, errQuota
		case e.Code == "FailedOperation.ImageNoText":
			return Text{}, nil
		default:
			return Text{}, errResponse
		}
	}
	if out.Response.TextDetections == nil {
		return Text{}, errResponse
	}
	var t Text
	for _, line := range out.Response.TextDetections {
		q := line.ItemPolygon.quad()
		if len(line.Polygon) == 4 {
			copy(q[:], line.Polygon)
		}
		if line.Confidence != nil {
			*line.Confidence /= 100
		}
		t.addLine(line.DetectedText, q, line.Confidence)
	}
	return t, nil
}

func volcOCR(ctx context.Context, c Credentials, encoded string) (Text, error) {
	const endpoint = "https://visual.volcengineapi.com/?Action=OCRNormal&Version=2020-08-26"
	body := []byte(url.Values{"image_base64": {encoded}}.Encode())
	if len(body) > cloudImageLimit[config.OCRVolcengine] {
		return Text{}, pipeline.ErrLimit
	}
	var out struct {
		Code int
		Data struct {
			Texts    []string   `json:"line_texts"`
			Rects    []rect     `json:"line_rects"`
			Probs    []*float64 `json:"line_probs"`
			Polygons [][][2]float64
		}
	}
	err := post(ctx, endpoint, formType, body, func(r *http.Request) {
		cloudsign.Volcengine(r, body, c.Access, c.Secret, "cv", formType, time.Now())
	}, &out)
	if err != nil {
		return Text{}, err
	}
	d := out.Data
	if out.Code != 10000 || d.Texts == nil {
		return Text{}, errResponse
	}
	var t Text
	for i, text := range d.Texts {
		var q pipeline.Quad
		if i < len(d.Polygons) && len(d.Polygons[i]) == 4 {
			for j, xy := range d.Polygons[i] {
				q[j] = pipeline.Point{X: xy[0], Y: xy[1]}
			}
		} else if i < len(d.Rects) {
			q = d.Rects[i].quad()
		}
		var score *float64
		if i < len(d.Probs) {
			score = d.Probs[i]
		}
		t.addLine(text, q, score)
	}
	return t, nil
}
