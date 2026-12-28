package cli

import "encoding/json"

// chatKept are the fields of a kept chat that this program doesn't know. The
// page and the terminal write the same chats, and the page knows more: what
// the terminal saves has them again, as they were.
type chatKept map[string]json.RawMessage

// chatReadKept reads data into known, and returns the fields that known would
// lose: those it has no place for, and empty ones that it leaves out.
func chatReadKept(data []byte, known any) (chatKept, error) {
	if err := json.Unmarshal(data, known); err != nil {
		return nil, err
	}
	var all, written chatKept
	if json.Unmarshal(data, &all) != nil || len(all) == 0 {
		return nil, nil // null
	}
	again, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(again, &written); err != nil {
		return nil, err
	}
	for name := range written {
		delete(all, name)
	}
	return all, nil
}

func chatWriteKept(known any, kept chatKept) ([]byte, error) {
	data, err := json.Marshal(known)
	if err != nil || len(kept) == 0 {
		return data, err
	}
	all := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	for name, value := range kept {
		if _, is := all[name]; !is {
			all[name] = value
		}
	}
	return json.Marshal(all)
}

// The plain types are the same without these methods, which would call
// themselves.
type (
	chatPlainDocument chatDocument
	chatPlainMessage  chatMessage
	chatPlainPart     chatMessagePart
	chatPlainPoint    chatPartPoint
	chatPlainMeta     chatMeta
)

func (d *chatDocument) UnmarshalJSON(data []byte) (err error) {
	d.kept, err = chatReadKept(data, (*chatPlainDocument)(d))
	return err
}

func (d chatDocument) MarshalJSON() ([]byte, error) {
	return chatWriteKept(chatPlainDocument(d), d.kept)
}

func (m *chatMessage) UnmarshalJSON(data []byte) (err error) {
	m.kept, err = chatReadKept(data, (*chatPlainMessage)(m))
	return err
}

func (m chatMessage) MarshalJSON() ([]byte, error) {
	return chatWriteKept(chatPlainMessage(m), m.kept)
}

func (p *chatMessagePart) UnmarshalJSON(data []byte) (err error) {
	p.kept, err = chatReadKept(data, (*chatPlainPart)(p))
	return err
}

func (p chatMessagePart) MarshalJSON() ([]byte, error) {
	return chatWriteKept(chatPlainPart(p), p.kept)
}

func (p *chatPartPoint) UnmarshalJSON(data []byte) (err error) {
	p.kept, err = chatReadKept(data, (*chatPlainPoint)(p))
	return err
}

func (p chatPartPoint) MarshalJSON() ([]byte, error) {
	return chatWriteKept(chatPlainPoint(p), p.kept)
}

func (m *chatMeta) UnmarshalJSON(data []byte) (err error) {
	m.kept, err = chatReadKept(data, (*chatPlainMeta)(m))
	return err
}

func (m chatMeta) MarshalJSON() ([]byte, error) {
	return chatWriteKept(chatPlainMeta(m), m.kept)
}
