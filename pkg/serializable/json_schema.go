package serializable

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/partite-ai/optional"
)

type SerializedType interface {
	json.Marshaler
	AsMap() map[string]any
	AsVMap() VMap
}

func JsonSchemaFromType(t Type, opts ...JsonSchemaSerializerOption) SerializedType {
	raw := t.rawJsonSchema()
	for _, opt := range opts {
		// If we're going to include grounding instructions, we can't use the raw schema.
		if _, ok := opt.(jsonSchemaOptionIncludeGroundingInstructions); ok {
			raw = Optional[[]byte]{}
			break
		}
	}
	switch t := t.(type) {
	case *TString:
		var m orderedMap
		m.append("type", VString("string"))

		if t.MinLength.Set {
			m.append("minLength", VFloat(t.MinLength.Value))
		}

		if t.MaxLength.Set {
			m.append("maxLength", VFloat(t.MaxLength.Value))
		}
		return serializedType{m, raw}
	case *TNumber[VInt]:
		var m orderedMap
		m.append("type", VString("integer"))

		if t.Minimum.Set {
			m.append("minimum", VFloat(float64(t.Minimum.Value)))
		}

		if t.ExclusiveMinimum.Set {
			m.append("exclusiveMinimum", VFloat(float64(t.ExclusiveMinimum.Value)))
		}

		if t.Maximum.Set {
			m.append("maximum", VFloat(float64(t.Maximum.Value)))
		}

		if t.ExclusiveMaximum.Set {
			m.append("exclusiveMaximum", VFloat(float64(t.ExclusiveMaximum.Value)))
		}
		return serializedType{m, raw}
	case *TNumber[VFloat]:
		var m orderedMap
		m.append("type", VString("number"))

		if t.Minimum.Set {
			m.append("minimum", VFloat(t.Minimum.Value))
		}

		if t.ExclusiveMinimum.Set {
			m.append("exclusiveMinimum", VFloat(t.ExclusiveMinimum.Value))
		}

		if t.Maximum.Set {
			m.append("maximum", VFloat(t.Maximum.Value))
		}

		if t.ExclusiveMaximum.Set {
			m.append("exclusiveMaximum", VFloat(t.ExclusiveMaximum.Value))
		}
		return serializedType{m, raw}
	case *TBool:
		var m orderedMap
		m.append("type", VString("boolean"))
		return serializedType{m, raw}
	case *TList:
		var m orderedMap
		m.append("type", VString("array"))
		m.append("items", JsonSchemaFromType(t.Items, opts...).AsVMap())
		return serializedType{m, raw}
	case *TMap:
		var m orderedMap
		m.append("type", VString("object"))

		var properties orderedMap
		required := make(simpleList[Value], 0, len(t.Properties))
		for _, prop := range t.Properties {
			propType := JsonSchemaFromType(prop.Type, opts...).AsVMap().(orderedMap)
			var desc strings.Builder
			desc.WriteString(prop.Description)
			for _, opt := range opts {
				opt.modifyDescription(&prop, &desc)
			}

			if prop.Required {
				required = append(required, VString(prop.Name))
			}

			propType.set("description", VString(desc.String()))
			if prop.GroundingConfiguration != nil {
				var groundingConfig orderedMap
				groundingConfig.set("enabled", VBool(prop.GroundingConfiguration.Enabled))
				groundingConfig.set("minimumCitationCount", VFloat(float64(prop.GroundingConfiguration.MinimumCitationCount)))
				groundingConfig.set("validateText", VBool(prop.GroundingConfiguration.ValidateText))
				groundingConfig.set("preserveCitations", VBool(prop.GroundingConfiguration.PreserveCitations))
				propType.set("x-partite-grounding-config", groundingConfig)
			}
			properties.append(prop.Name, propType)
		}

		m.append("properties", properties)
		m.append("required", required)

		if t.AdditionalProperties.HasValue() {
			m.append("additionalProperties", VBool(t.AdditionalProperties.Value()))
		}

		return serializedType{m, raw}
	case *TReference:
		var m orderedMap
		m.append("type", VString("object"))
		m.append("x-partite-ref-type", VString(t.ReferenceType))
		m.append("format", VString("x-partite-ref"))
		return serializedType{m, raw}
	default:
		panic("unsupported type")
	}

}
func TypeFromJsonSchema(reader io.Reader) (Type, error) {
	bytes, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to read JSON schema: %w", err)
	}
	var v orderedJsonValue
	if err := json.Unmarshal(bytes, &v); err != nil {
		return nil, fmt.Errorf("failed to decode JSON schema: %w", err)
	}

	if v.v == nil {
		return nil, nil
	}

	schema, ok := v.v.(orderedMap)
	if !ok {
		return nil, fmt.Errorf("expected schema to be an object")
	}

	return typeFromJsonSchema(schema, Optional[[]byte]{Value: bytes, Set: true})
}

func TypeFromJsonSchemaMap(m map[string]any) (Type, error) {
	v, err := ReadDeserializedJSON(m)
	if err != nil {
		return nil, fmt.Errorf("failed to read deserialized JSON: %w", err)
	}

	if v == nil {
		return nil, nil
	}

	schema, ok := v.(VMap)
	if !ok {
		return nil, fmt.Errorf("expected schema to be an object")
	}

	return typeFromJsonSchema(schema, Optional[[]byte]{})
}

func typeFromJsonSchema(schema VMap, raw Optional[[]byte]) (Type, error) {
	schemaType, ok := GetMapValue[VString](schema, "type")
	if !ok {
		return nil, fmt.Errorf("type field is not present or not a string")
	}

	var allowedProperties []string
	var result Type
	switch schemaType {
	case "number":
		allowedProperties = []string{"minimum", "exclusiveMinimum", "maximum", "exclusiveMaximum"}

		n := &TNumber[VFloat]{
			rawSchema: raw,
		}
		if minimum, ok := schema.Get("minimum"); ok {
			switch minimum := minimum.(type) {
			case VFloat:
				n.Minimum = Optional[VFloat]{Value: minimum, Set: true}
			case VInt:
				n.Minimum = Optional[VFloat]{Value: VFloat(minimum), Set: true}
			default:
				return nil, fmt.Errorf("minimum is not a number")
			}
		}

		if exclusiveMinimum, ok := schema.Get("exclusiveMinimum"); ok {
			switch exclusiveMinimum := exclusiveMinimum.(type) {
			case VBool:
				if exclusiveMinimum {
					n.ExclusiveMinimum = n.Minimum
					n.Minimum = Optional[VFloat]{Set: false}
				}
			case VFloat:
				n.ExclusiveMinimum = Optional[VFloat]{Value: exclusiveMinimum, Set: true}
			case VInt:
				n.ExclusiveMinimum = Optional[VFloat]{Value: VFloat(exclusiveMinimum), Set: true}
			default:
				return nil, fmt.Errorf("exclusiveMinimum is not a boolean or number")
			}
		}

		if maximum, ok := schema.Get("maximum"); ok {
			switch maximum := maximum.(type) {
			case VFloat:
				n.Maximum = Optional[VFloat]{Value: VFloat(maximum), Set: true}
			case VInt:
				n.Maximum = Optional[VFloat]{Value: VFloat(maximum), Set: true}
			default:
				return nil, fmt.Errorf("maximum is not a number")
			}
		}

		if exclusiveMaximum, ok := schema.Get("exclusiveMaximum"); ok {
			switch exclusiveMaximum := exclusiveMaximum.(type) {
			case VBool:
				if exclusiveMaximum {
					n.ExclusiveMaximum = n.Maximum
					n.Maximum = Optional[VFloat]{Set: false}
				}
			case VFloat:
				n.ExclusiveMaximum = Optional[VFloat]{Value: exclusiveMaximum, Set: true}
			case VInt:
				n.ExclusiveMaximum = Optional[VFloat]{Value: VFloat(exclusiveMaximum), Set: true}
			default:
				return nil, fmt.Errorf("exclusiveMaximum is not a boolean or number")
			}
		}

		result = n
	case "integer":
		allowedProperties = []string{"minimum", "exclusiveMinimum", "maximum", "exclusiveMaximum"}

		n := &TNumber[VInt]{
			rawSchema: raw,
		}
		if minimum, ok := schema.Get("minimum"); ok {
			switch minimum := minimum.(type) {
			case VFloat:
				if minimum != VFloat(VInt(minimum)) {
					return nil, fmt.Errorf("minimum is not an integer")
				}
				n.Minimum = Optional[VInt]{Value: VInt(minimum), Set: true}
			case VInt:
				n.Minimum = Optional[VInt]{Value: minimum, Set: true}
			default:
				return nil, fmt.Errorf("minimum is not a number")
			}
		}

		if exclusiveMinimum, ok := schema.Get("exclusiveMinimum"); ok {
			switch exclusiveMinimum := exclusiveMinimum.(type) {
			case VBool:
				if exclusiveMinimum {
					n.ExclusiveMinimum = n.Minimum
					n.Minimum = Optional[VInt]{Set: false}
				}
			case VInt:
				n.ExclusiveMinimum = Optional[VInt]{Value: exclusiveMinimum, Set: true}
			case VFloat:
				if exclusiveMinimum != VFloat(VInt(exclusiveMinimum)) {
					return nil, fmt.Errorf("exclusiveMinimum is not an integer")
				}
				n.ExclusiveMinimum = Optional[VInt]{Value: VInt(exclusiveMinimum), Set: true}
			default:
				return nil, fmt.Errorf("exclusiveMinimum is not a boolean or number")
			}
		}

		if maximum, ok := schema.Get("maximum"); ok {
			switch maximum := maximum.(type) {
			case VFloat:
				if maximum != VFloat(VInt(maximum)) {
					return nil, fmt.Errorf("maximum is not an integer")
				}
				n.Maximum = Optional[VInt]{Value: VInt(maximum), Set: true}
			case VInt:
				n.Maximum = Optional[VInt]{Value: maximum, Set: true}
			default:
				return nil, fmt.Errorf("maximum is not a number")
			}
		}

		if exclusiveMaximum, ok := schema.Get("exclusiveMaximum"); ok {
			switch exclusiveMaximum := exclusiveMaximum.(type) {
			case VBool:
				if exclusiveMaximum {
					n.ExclusiveMaximum = n.Maximum
					n.Maximum = Optional[VInt]{Set: false}
				}
			case VInt:
				n.ExclusiveMaximum = Optional[VInt]{Value: exclusiveMaximum, Set: true}
			case VFloat:
				if exclusiveMaximum != VFloat(VInt(exclusiveMaximum)) {
					return nil, fmt.Errorf("exclusiveMaximum is not an integer")
				}
				n.ExclusiveMaximum = Optional[VInt]{Value: VInt(exclusiveMaximum), Set: true}
			default:
				return nil, fmt.Errorf("exclusiveMaximum is not a boolean or number")
			}
		}

		result = n
	case "string":
		allowedProperties = []string{"minLength", "maxLength"}

		s := &TString{
			rawSchema: raw,
		}
		if minLength, ok := schema.Get("minLength"); ok {
			switch minLength := minLength.(type) {
			case VFloat:
				if minLength != VFloat(VInt(minLength)) {
					return nil, fmt.Errorf("minLength is not an integer")
				}
				s.MinLength = Optional[int]{Value: int(minLength), Set: true}
			case VInt:
				s.MinLength = Optional[int]{Value: int(minLength), Set: true}
			default:
				return nil, fmt.Errorf("minLength is not a number")
			}
		}
		if maxLength, ok := schema.Get("maxLength"); ok {
			switch maxLength := maxLength.(type) {
			case VFloat:
				if maxLength != VFloat(VInt(maxLength)) {
					return nil, fmt.Errorf("maxLength is not an integer")
				}
				s.MaxLength = Optional[int]{Value: int(maxLength), Set: true}
			case VInt:
				s.MaxLength = Optional[int]{Value: int(maxLength), Set: true}
			default:
				return nil, fmt.Errorf("maxLength is not a number")
			}
		}
		result = s
	case "boolean":
		result = &TBool{
			rawSchema: raw,
		}
	case "array":
		allowedProperties = []string{"items", "minItems", "maxItems"}

		list := &TList{
			rawSchema: raw,
		}

		if items, ok := schema.Get("items"); ok {
			items, ok := items.(VMap)
			if ok {
				items, err := typeFromJsonSchema(items, Optional[[]byte]{})
				if err != nil {
					return nil, err
				}
				list.Items = items
			} else {
				return nil, fmt.Errorf("items is not an object")
			}
		} else {
			return nil, fmt.Errorf("items is missing")
		}

		if minItems, ok := schema.Get("minItems"); ok {
			switch minItems := minItems.(type) {
			case VFloat:
				if minItems != VFloat(VInt(minItems)) {
					return nil, fmt.Errorf("minItems is not an integer")
				}
				list.MinItems = Optional[int]{Value: int(minItems), Set: true}
			case VInt:
				list.MinItems = Optional[int]{Value: int(minItems), Set: true}
			default:
				return nil, fmt.Errorf("minItems is not a number")
			}
		}

		if maxItems, ok := schema.Get("maxItems"); ok {
			switch maxItems := maxItems.(type) {
			case VFloat:
				if maxItems != VFloat(VInt(maxItems)) {
					return nil, fmt.Errorf("maxItems is not an integer")
				}
				list.MaxItems = Optional[int]{Value: int(maxItems), Set: true}
			case VInt:
				list.MaxItems = Optional[int]{Value: int(maxItems), Set: true}
			default:
				return nil, fmt.Errorf("maxItems is not a number")
			}
		}
		result = list
	case "object":
		format, _ := GetMapValue[VString](schema, "format")
		switch format {
		case "x-partite-ref":
			allowedProperties = []string{"format", "x-partite-ref-type"}
			refType, _ := GetMapValue[VString](schema, "x-partite-ref-type")
			result = &TReference{
				ReferenceType: string(refType),
				rawSchema:     raw,
			}
		default:
			allowedProperties = []string{"properties", "required", "additionalProperties"}

			tMap := &TMap{
				rawSchema: raw,
			}

			requiredSet := make(map[string]struct{})
			required, hasRequired := schema.Get("required")
			if hasRequired {
				requiredAny, ok := required.(VList)
				if !ok {
					return nil, fmt.Errorf("required is not an array")
				}

				var iterErr error
				for _, v := range requiredAny.Items(&iterErr) {
					requiredString, ok := v.(VString)
					if !ok {
						return nil, fmt.Errorf("required property is not a string")
					}
					requiredSet[string(requiredString)] = struct{}{}
				}
				if iterErr != nil {
					return nil, iterErr
				}
			}

			additionalProperties, hasAdditionalProperties := schema.Get("additionalProperties")
			if hasAdditionalProperties {
				additionalPropertiesBool, ok := additionalProperties.(VBool)
				if !ok {
					return nil, fmt.Errorf("additionalProperties is not a boolean")
				}
				tMap.AdditionalProperties = optional.Of(bool(additionalPropertiesBool))
			}

			if props, ok := GetMapValue[VMap](schema, "properties"); ok {
				for name, prop := range props.Items() {
					propMap, ok := prop.(VMap)
					if ok {
						var propMapCopy orderedMap
						for k, v := range propMap.Items() {
							if k == "description" || k == "x-partite-grounding-config" {
								continue
							}
							propMapCopy.append(k, v)
						}

						propType, err := typeFromJsonSchema(propMapCopy, Optional[[]byte]{})
						if err != nil {
							return nil, fmt.Errorf("property %q: %w", name, err)
						}
						description, ok := GetMapValue[VString](propMap, "description")
						if !ok {
							return nil, fmt.Errorf("property %q is missing a description", name)
						}

						_, isRequired := requiredSet[name]

						prop := TProperty{
							Name:        name,
							Type:        propType,
							Description: string(description),
							Required:    isRequired,
						}

						groundingConfig, hasGroundingConfig := GetMapValue[VMap](propMap, "x-partite-grounding-config")
						if hasGroundingConfig {
							enabled := true
							if b, ok := GetMapValue[VBool](groundingConfig, "enabled"); ok {
								enabled = bool(b)
							}

							var minimumCitationCount int
							mcc, hasMCC := groundingConfig.Get("minimumCitationCount")
							if hasMCC {
								switch mcc := mcc.(type) {
								case VFloat:
									minimumCitationCount = int(mcc)
								case VInt:
									minimumCitationCount = int(mcc)
								case nil:
									minimumCitationCount = 0
								default:
									return nil, fmt.Errorf("property %q grounding configuration minimumCitationCount is not a number", name)
								}
							}

							var validateText bool
							if vt, ok := GetMapValue[VBool](groundingConfig, "validateText"); ok {
								validateText = bool(vt)
							}

							var preserveCitations bool
							if pc, ok := GetMapValue[VBool](groundingConfig, "preserveCitations"); ok {
								preserveCitations = bool(pc)
							}

							prop.GroundingConfiguration = &GroundingConfiguration{
								Enabled:              enabled,
								MinimumCitationCount: minimumCitationCount,
								ValidateText:         validateText,
								PreserveCitations:    preserveCitations,
							}
						}
						tMap.Properties = append(tMap.Properties, prop)
					} else {
						return nil, fmt.Errorf("property %q is not an object", name)
					}
				}
			} else {
				return nil, fmt.Errorf("properties is not an object")
			}

			result = tMap
		}
	default:
		return nil, fmt.Errorf("unsupported type %q", string(schemaType))
	}

	for prop := range schema.Items() {
		if prop == "type" {
			continue
		}

		if !slices.Contains(allowedProperties, prop) {
			return nil, fmt.Errorf("property %q is not allowed", prop)
		}
	}

	return result, nil
}

type JsonSchemaSerializerOption interface {
	modifyDescription(prop *TProperty, desc *strings.Builder)
}

var JsonSchemaSerializerOptionIncludeGroundingInstructions jsonSchemaOptionIncludeGroundingInstructions

type jsonSchemaOptionIncludeGroundingInstructions struct{}

func (jsonSchemaOptionIncludeGroundingInstructions) modifyDescription(prop *TProperty, desc *strings.Builder) {
	if prop.GroundingConfiguration != nil && prop.GroundingConfiguration.Enabled {
		fmt.Fprintf(desc, "\n[include_citations: min_count=%v, validate_text:%v]", prop.GroundingConfiguration.MinimumCitationCount, prop.GroundingConfiguration.ValidateText)
	}
}
