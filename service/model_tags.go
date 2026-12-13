package service

import "strings"

// ModelTags resolves the same public model ID for authorization and relay.
type ModelTags struct {
	Base                 string
	Floor, Nitro, Online bool
}

func ParseModelTags(raw string) ModelTags {
	r := ModelTags{Base: strings.TrimSpace(raw)}
	for {
		idx := strings.LastIndexByte(r.Base, ':')
		if idx < 0 {
			break
		}
		switch strings.ToLower(r.Base[idx+1:]) {
		case "floor":
			r.Floor = true
		case "nitro":
			r.Nitro = true
		case "online":
			r.Online = true
		default:
			return r
		}
		r.Base = strings.TrimSpace(r.Base[:idx])
	}
	if r.Base == "" {
		return ModelTags{Base: strings.TrimSpace(raw)}
	}
	return r
}
