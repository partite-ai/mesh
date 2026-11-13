package serializable

type serializedType struct {
	m   orderedMap
	raw Optional[[]byte]
}

func (st serializedType) MarshalJSON() ([]byte, error) {
	if st.raw.Set {
		return st.raw.Value, nil
	}
	return AppendRawJSON(nil, st.m)
}

func (st serializedType) AsMap() map[string]any {
	converted, _ := ToRawDeserializedJSON(st.m)
	if converted == nil {
		return nil
	}
	return converted.(map[string]any)
}

func (st serializedType) AsVMap() VMap {
	return st.m
}
