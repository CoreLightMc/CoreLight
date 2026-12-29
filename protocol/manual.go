package protocol

import (
	"fmt"

	"corelight/nbt"
	"github.com/google/uuid"
)

// This file holds methods the translator leaves out.

func flip(ms ...map[int64]int64) map[int64]int64 {
	o := map[int64]int64{}
	for _, m := range ms {
		for k, v := range m {
			o[v] = k
		}
	}
	return o
}

var (
	legacyToAction = flip(ItemStackRequestActionType_LEGACY_ONLY_TYPES, ItemStackRequestActionType_PRE_1_26_60_INNER_TYPES)
	outerToAction  = flip(ItemStackRequestActionType_PRE_1_26_60_OUTER_TYPES)
)

func ItemStackRequestActionType_FromLegacyId(id int64) *int64 { return mapGet(legacyToAction, id) }
func ItemStackRequestActionType_FromPre1_26_60OuterId(id int64) *int64 {
	return mapGet(outerToAction, id)
}

// ToJsonString returns the name of the piece in the login of older clients.
func (p PersonaSkinPieceType) ToJsonString() string {
	for k, v := range PersonaSkinPieceType_JSON_STRING_TO_CASE {
		if v == p {
			return k
		}
	}
	panic(decodeError("no JSON name for persona piece " + string(p)))
}

func (p *RequestAbilityPacket) EncodePayload(out *Writer, protocolId int64) {
	out.VarIntWriteSignedInt(p.AbilityId)
	b, isBool := p.AbilityValue.(bool)
	f, _ := p.AbilityValue.(float64)
	if isBool {
		out.ByteWriteUnsigned(RequestAbilityPacket_VALUE_TYPE_BOOL)
	} else {
		out.ByteWriteUnsigned(RequestAbilityPacket_VALUE_TYPE_FLOAT)
	}
	CommonTypes_PutBool(out, b)
	out.LEWriteFloat(f)
}

// The data of this packet is a compound without its first and last bytes: no type, no name.

func (p *LevelEventGenericPacket) DecodePayload(in *Reader, protocolId int64) {
	p.EventId = in.VarIntReadSignedInt()
	c, n, err := nbt.ReadCompound(append([]byte{nbt.TagCompound, 0}, in.b[in.off:]...), nbt.Network)
	if err != nil {
		panic(decodeError(err.Error()))
	}
	in.off += n - 2
	p.EventData = c
}

func (p *LevelEventGenericPacket) EncodePayload(out *Writer, protocolId int64) {
	out.VarIntWriteSignedInt(p.EventId)
	out.b = append(out.b, nbt.Write(p.EventData, nbt.Network)[2:]...)
}

func ShapedRecipe_Decode(in *Reader, protocolId int64) *ShapedRecipe {
	id := CommonTypes_GetString(in)
	width, height := in.VarIntReadSignedInt(), in.VarIntReadSignedInt()
	if width < 1 || width > 3 || height < 1 || height > 3 {
		panic(decodeError(fmt.Sprintf("bad recipe size %dx%d", width, height)))
	}
	if protocolId >= PROTOCOL_1_26_40 {
		if n := in.VarIntReadUnsignedInt(); n != width*height {
			panic(decodeError(fmt.Sprintf("%d ingredients in a recipe of %dx%d", n, width, height)))
		}
	}
	input := make([][]*RecipeIngredient, height)
	for y := range input {
		for x := int64(0); x < width; x++ {
			input[y] = append(input[y], CommonTypes_GetRecipeIngredient(in, protocolId))
		}
	}
	output := CommonTypes_ReadList(in, func(in *Reader) *ItemStack { return CommonTypes_GetItemStackWithoutStackId(in, protocolId) }, -1)
	var u uuid.UUID = CommonTypes_GetUUID(in)
	block, priority, symmetric := CommonTypes_GetString(in), in.VarIntReadSignedInt(), true
	var unlock *RecipeUnlockingRequirement
	if protocolId >= PROTOCOL_1_20_80 {
		symmetric = CommonTypes_GetBool(in)
		if protocolId >= PROTOCOL_1_26_40 {
			unlock = CommonTypes_ReadOptionalRef(in, func(in *Reader) *RecipeUnlockingRequirement { return RecipeUnlockingRequirement_Read(in, protocolId) })
		} else if protocolId >= PROTOCOL_1_21_0 {
			unlock = RecipeUnlockingRequirement_Read(in, protocolId)
		}
	}
	return NewShapedRecipe(id, input, output, u, block, priority, symmetric, unlock, CommonTypes_ReadRecipeNetId(in))
}

var soundNames = func() map[int64]string {
	m := make(map[int64]string, len(LevelSoundEvent_SOUND_IDS))
	for k, v := range LevelSoundEvent_SOUND_IDS {
		m[v] = k
	}
	return m
}()

// Newer clients are sent the names of sounds instead of their numbers.

func LevelSoundEvent_ToId(name string) int64 {
	if id, ok := LevelSoundEvent_SOUND_IDS[name]; ok {
		return id
	}
	return -1
}
func LevelSoundEvent_ToString(id int64) string {
	if s, ok := soundNames[id]; ok {
		return s
	}
	return "unknown"
}

// Write encodes a camera preset using the fields available to the selected protocol.
func (p *CameraPreset) Write(out *Writer, protocolId int64) {
	CommonTypes_PutString(out, p.Name)
	CommonTypes_PutString(out, p.Parent)
	CommonTypes_WriteOptional(out, p.XPosition, (*Writer).LEWriteFloat)
	CommonTypes_WriteOptional(out, p.YPosition, (*Writer).LEWriteFloat)
	CommonTypes_WriteOptional(out, p.ZPosition, (*Writer).LEWriteFloat)
	CommonTypes_WriteOptional(out, p.Pitch, (*Writer).LEWriteFloat)
	CommonTypes_WriteOptional(out, p.Yaw, (*Writer).LEWriteFloat)
	if protocolId >= PROTOCOL_1_21_20 {
		if protocolId >= PROTOCOL_1_21_30 {
			CommonTypes_WriteOptional(out, p.RotationSpeed, (*Writer).LEWriteFloat)
			CommonTypes_WriteOptional(out, p.SnapToTarget, CommonTypes_PutBool)
			if protocolId >= PROTOCOL_1_21_40 {
				CommonTypes_WriteOptional(out, p.HorizontalRotationLimit, CommonTypes_PutVector2)
				CommonTypes_WriteOptional(out, p.VerticalRotationLimit, CommonTypes_PutVector2)
				CommonTypes_WriteOptional(out, p.ContinueTargeting, CommonTypes_PutBool)
				if protocolId >= PROTOCOL_1_21_50 {
					CommonTypes_WriteOptional(out, p.BlockListeningRadius, (*Writer).LEWriteFloat)
				}
			}
		}
		CommonTypes_WriteOptional(out, p.ViewOffset, CommonTypes_PutVector2)
		if protocolId >= PROTOCOL_1_21_30 {
			CommonTypes_WriteOptional(out, p.EntityOffset, CommonTypes_PutVector3)
		}
		CommonTypes_WriteOptional(out, p.Radius, (*Writer).LEWriteFloat)
		if protocolId >= PROTOCOL_1_21_60 {
			CommonTypes_WriteOptional(out, p.YawLimitMin, (*Writer).LEWriteFloat)
			CommonTypes_WriteOptional(out, p.YawLimitMax, (*Writer).LEWriteFloat)
		}
	}
	CommonTypes_WriteOptional(out, p.AudioListenerType, (*Writer).ByteWriteUnsigned)
	CommonTypes_WriteOptional(out, p.PlayerEffects, CommonTypes_PutBool)
	if protocolId >= PROTOCOL_1_21_40 {
		if protocolId <= PROTOCOL_1_21_80 {
			CommonTypes_WriteOptional(out, p.AlignTargetAndCameraForward, CommonTypes_PutBool)
		}
		if protocolId >= PROTOCOL_1_21_50 {
			if protocolId >= PROTOCOL_1_21_60 {
				CommonTypes_WriteOptionalRef(out, p.AimAssist, func(out *Writer, v *CameraPresetAimAssist) { v.Write(out) })
				if protocolId >= PROTOCOL_1_21_80 {
					CommonTypes_WriteOptional(out, p.ControlScheme, func(out *Writer, v ControlScheme) { out.ByteWriteUnsigned(int64(v)) })
				}
			} else {
				// Protocol 766 carries an optional boolean, not the full aim-assist structure.
				CommonTypes_WriteOptionalRef(out, p.AimAssist, func(out *Writer, _ *CameraPresetAimAssist) { CommonTypes_PutBool(out, true) })
			}
		}
	}
	if protocolId >= PROTOCOL_1_26_50 {
		CommonTypes_PutBool(out, p.ApplyInheritedStartingRotation)
		CommonTypes_WriteOptional(out, p.StartingRotation, CommonTypes_PutVector2)
	}
}

func (p *CameraPresetsPacket) FromNBT(c *nbt.Compound) {
	p.Presets = nil
	l := c.GetListTag("presets")
	if l == nil {
		panic(decodeError("missing presets"))
	}
	for _, t := range l.Values {
		x, ok := t.(*nbt.Compound)
		if !ok {
			panic(decodeError("a preset is not a compound"))
		}
		p.Presets = append(p.Presets, CameraPreset_FromNBT(x))
	}
}

func CameraSetInstruction_ParseVec3(c *nbt.Compound, name string) *Vector3 {
	t := c.GetTag(name)
	if t == nil {
		return nil
	}
	l, _ := t.(*nbt.List)
	if l.Len() != 3 || l.Elem != nbt.TagFloat {
		panic(decodeError(name + " should be a list of 3 floats"))
	}
	return &Vector3{float64(l.Values[0].(nbt.Float)), float64(l.Values[1].(nbt.Float)), float64(l.Values[2].(nbt.Float))}
}
func (p *PrimitiveShapeTextPayload) Write(out *Writer) { p.WriteFor(out, CURRENT_PROTOCOL) }
