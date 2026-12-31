package cli

// A picture that another program sends with a request (door_mcp.go), such as
// the window that the person has in front of them. It is beside the tool's
// arguments, in _meta: the program puts it there itself, and its model, which
// can't write one, never hears of it. The list of tools says which take one.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
)

const (
	doorPictureMeta = "sh.hi5/picture"
	// doorPictureMost leaves room for the words, in a message of mcpBodyMost.
	doorPictureMost = 700 << 10
	doorPictureSide = 8192
)

type doorPicture struct {
	Name, Mime string
	Data       []byte
}

// url is the picture as a model takes it.
func (p *doorPicture) url() string {
	return "data:" + p.Mime + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
}

type doorPictureKey struct{}

// doorPictureOf is the picture that came with this request, nil without one.
func doorPictureOf(ctx context.Context) *doorPicture {
	picture, _ := ctx.Value(doorPictureKey{}).(*doorPicture)
	return picture
}

// doorWithPicture reads the picture for a tool. A wrong one stops the request:
// words that lean on a picture that isn't there would mislead who gets them.
func doorWithPicture(ctx context.Context, tool pageTool, coded string) (context.Context, error) {
	if !tool.Picture {
		return ctx, fmt.Errorf("%s takes no picture. Nothing was done", tool.Name)
	}
	data, err := base64.StdEncoding.DecodeString(coded)
	if err != nil {
		return ctx, errors.New("the picture isn't in base64. Nothing was passed on")
	}
	if len(data) > doorPictureMost {
		return ctx, fmt.Errorf("the picture is larger than %d KB. Nothing was passed on", doorPictureMost>>10)
	}
	size, kind, err := image.DecodeConfig(bytes.NewReader(data))
	ending := map[string]string{"jpeg": ".jpg", "png": ".png"}[kind]
	if err != nil || ending == "" || size.Width < 1 || size.Height < 1 || size.Width > doorPictureSide || size.Height > doorPictureSide {
		return ctx, fmt.Errorf("the picture isn't a JPEG or PNG of at most %d pixels a side. Nothing was passed on", doorPictureSide)
	}
	return context.WithValue(ctx, doorPictureKey{}, &doorPicture{Name: "screen-" + randomHex(3) + ending, Mime: "image/" + kind, Data: data}), nil
}
