package types

import (
	"fmt"
	"strings"

	"github.com/piaofutong/protoc-gen-gostruct/internal/constants"
	"google.golang.org/protobuf/types/descriptorpb"
)

// TypeConverter 类型转换器
type TypeConverter struct {
	// 可以添加配置选项
	crossPackageImports map[string]string // 跨包导入映射：类型名 -> 包别名
}

// NewTypeConverter 创建新的类型转换器
func NewTypeConverter() *TypeConverter {
	return &TypeConverter{
		crossPackageImports: make(map[string]string),
	}
}

// ConvertFieldType 将protobuf字段类型转换为Go类型
func (tc *TypeConverter) ConvertFieldType(field *descriptorpb.FieldDescriptorProto, parentMessage ...*descriptorpb.DescriptorProto) string {
	// 处理map字段
	if len(parentMessage) > 0 && tc.isMapField(field, parentMessage[0]) {
		return tc.getMapType(field, parentMessage[0])
	}

	// 获取基础类型
	baseType := tc.getBaseType(field)

	// 处理repeated字段
	if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return "[]" + baseType
	}

	return baseType
}

// getBaseType 获取基础类型
func (tc *TypeConverter) getBaseType(field *descriptorpb.FieldDescriptorProto) string {
	switch field.GetType() {
	case descriptorpb.FieldDescriptorProto_TYPE_DOUBLE:
		return "float64"
	case descriptorpb.FieldDescriptorProto_TYPE_FLOAT:
		return "float32"
	case descriptorpb.FieldDescriptorProto_TYPE_INT64:
		return "int64"
	case descriptorpb.FieldDescriptorProto_TYPE_UINT64:
		return "uint64"
	case descriptorpb.FieldDescriptorProto_TYPE_INT32:
		return "int32"
	case descriptorpb.FieldDescriptorProto_TYPE_FIXED64:
		return "uint64"
	case descriptorpb.FieldDescriptorProto_TYPE_FIXED32:
		return "uint32"
	case descriptorpb.FieldDescriptorProto_TYPE_BOOL:
		return "bool"
	case descriptorpb.FieldDescriptorProto_TYPE_STRING:
		return "string"
	case descriptorpb.FieldDescriptorProto_TYPE_GROUP:
		return "interface{}"
	case descriptorpb.FieldDescriptorProto_TYPE_MESSAGE:
		return tc.getMessageType(field)
	case descriptorpb.FieldDescriptorProto_TYPE_BYTES:
		return "[]byte"
	case descriptorpb.FieldDescriptorProto_TYPE_UINT32:
		return "uint32"
	case descriptorpb.FieldDescriptorProto_TYPE_ENUM:
		return tc.getEnumType(field)
	case descriptorpb.FieldDescriptorProto_TYPE_SFIXED32:
		return "int32"
	case descriptorpb.FieldDescriptorProto_TYPE_SFIXED64:
		return "int64"
	case descriptorpb.FieldDescriptorProto_TYPE_SINT32:
		return "int32"
	case descriptorpb.FieldDescriptorProto_TYPE_SINT64:
		return "int64"
	default:
		return "interface{}"
	}
}

// getMessageType 获取消息类型
func (tc *TypeConverter) getMessageType(field *descriptorpb.FieldDescriptorProto) string {
	typeName := field.GetTypeName()
	
	// 处理 protobuf 内置类型
	if wellKnownType := tc.getWellKnownType(typeName); wellKnownType != "" {
		return wellKnownType
	}

	// 处理自定义消息类型
	// 移除包名前缀，保留嵌套结构
	parts := strings.Split(typeName, ".")
	// 找到包名结束的位置（通常是第一个大写字母开头的部分）
	var typeNameParts []string
	for i, part := range parts {
		if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
			typeNameParts = parts[i:]
			break
		}
	}
	
	if len(typeNameParts) == 0 {
		// 如果没有找到大写开头的部分，使用最后一个部分
		typeNameParts = []string{parts[len(parts)-1]}
	}
	
	// 将嵌套类型用下划线连接，保持原有的下划线格式
	msgName := strings.Join(typeNameParts, "_")
	return "*" + msgName
}

// getWellKnownType 获取well-known类型
func (tc *TypeConverter) getWellKnownType(typeName string) string {
	switch {
	case strings.Contains(typeName, "google.protobuf.Timestamp"):
		return "*timestamppb.Timestamp"
	case strings.Contains(typeName, "google.protobuf.Any"):
		return "*anypb.Any"
	case strings.Contains(typeName, "google.protobuf.Struct"):
		return "*structpb.Struct"
	case strings.Contains(typeName, "google.protobuf.StringValue"):
		return "*wrapperspb.StringValue"
	case strings.Contains(typeName, "google.protobuf.Int32Value"):
		return "*wrapperspb.Int32Value"
	case strings.Contains(typeName, "google.protobuf.Int64Value"):
		return "*wrapperspb.Int64Value"
	case strings.Contains(typeName, "google.protobuf.UInt32Value"):
		return "*wrapperspb.UInt32Value"
	case strings.Contains(typeName, "google.protobuf.UInt64Value"):
		return "*wrapperspb.UInt64Value"
	case strings.Contains(typeName, "google.protobuf.BoolValue"):
		return "*wrapperspb.BoolValue"
	case strings.Contains(typeName, "google.protobuf.FloatValue"):
		return "*wrapperspb.FloatValue"
	case strings.Contains(typeName, "google.protobuf.DoubleValue"):
		return "*wrapperspb.DoubleValue"
	case strings.Contains(typeName, "google.protobuf.BytesValue"):
		return "*wrapperspb.BytesValue"
	case strings.Contains(typeName, "google.protobuf.Empty"):
		return "*emptypb.Empty"
	default:
		return ""
	}
}

// getEnumType 获取枚举类型
func (tc *TypeConverter) getEnumType(field *descriptorpb.FieldDescriptorProto) string {
	typeName := field.GetTypeName()
	// 移除包名前缀，保留嵌套结构
	parts := strings.Split(typeName, ".")
	// 找到包名结束的位置（通常是第一个大写字母开头的部分）
	var typeNameParts []string
	for i, part := range parts {
		if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
			typeNameParts = parts[i:]
			break
		}
	}
	
	if len(typeNameParts) == 0 {
		// 如果没有找到大写开头的部分，使用最后一个部分
		typeNameParts = []string{parts[len(parts)-1]}
	}
	
	// 将嵌套类型用下划线连接，保持原有的下划线格式
	enumName := strings.Join(typeNameParts, "_")
	return enumName
}

// isMapField 检查字段是否为 map 类型
func (tc *TypeConverter) isMapField(field *descriptorpb.FieldDescriptorProto, parentMessage *descriptorpb.DescriptorProto) bool {
	// map 字段必须是 repeated 类型且类型为 MESSAGE
	if field.GetLabel() != descriptorpb.FieldDescriptorProto_LABEL_REPEATED ||
		field.GetType() != descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
		return false
	}

	// 获取消息类型名
	typeName := field.GetTypeName()
	parts := strings.Split(typeName, ".")
	msgName := parts[len(parts)-1]

	// 检查是否以 Entry 结尾
	if !strings.HasSuffix(msgName, "Entry") {
		return false
	}

	// 在父消息的嵌套类型中查找对应的 Entry 类型
	for _, nested := range parentMessage.NestedType {
		if nested.GetName() == msgName {
			return tc.isMapEntryType(nested)
		}
	}

	return false
}

// isMapEntryType 检查消息是否为 map Entry 类型
func (tc *TypeConverter) isMapEntryType(message *descriptorpb.DescriptorProto) bool {
	// 检查是否有 map_entry 选项
	if message.Options != nil && message.Options.MapEntry != nil && message.GetOptions().GetMapEntry() {
		return true
	}

	// 检查字段结构是否符合 map entry 模式
	if len(message.Field) != 2 {
		return false
	}

	hasKey := false
	hasValue := false
	for _, entryField := range message.Field {
		if entryField.GetName() == "key" && entryField.GetNumber() == 1 {
			hasKey = true
		}
		if entryField.GetName() == "value" && entryField.GetNumber() == 2 {
			hasValue = true
		}
	}

	return hasKey && hasValue
}

// getMapType 获取 map 字段的 Go 类型
func (tc *TypeConverter) getMapType(field *descriptorpb.FieldDescriptorProto, parentMessage *descriptorpb.DescriptorProto) string {
	// 获取 Entry 类型名
	typeName := field.GetTypeName()
	parts := strings.Split(typeName, ".")
	msgName := parts[len(parts)-1]

	// 在父消息的嵌套类型中查找对应的 Entry 类型
	for _, nested := range parentMessage.NestedType {
		if nested.GetName() == msgName {
			var keyType, valueType string
			for _, entryField := range nested.Field {
				if entryField.GetName() == "key" {
					keyType = tc.getBaseType(entryField)
				}
				if entryField.GetName() == "value" {
					valueType = tc.getBaseType(entryField)
				}
			}
			return fmt.Sprintf("map[%s]%s", keyType, valueType)
		}
	}

	return "map[string]interface{}"
}

// GetJSONTag 获取JSON标签
func (tc *TypeConverter) GetJSONTag(fieldName string, omitEmpty bool) string {
	if omitEmpty {
		return fieldName + ",omitempty"
	}
	return fieldName
}

// ToCamelCase 将snake_case转换为CamelCase
func (tc *TypeConverter) ToCamelCase(s string) string {
	if s == "" {
		return s
	}

	parts := strings.Split(s, "_")
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "")
}

// IsWellKnownType 检查是否为well-known类型
func (tc *TypeConverter) IsWellKnownType(typeName string) bool {
	// 检查是否包含 google.protobuf，支持 .google.protobuf.Timestamp 这样的格式
	return strings.Contains(typeName, constants.WellKnownTypePrefix)
}

// GetMessageTypeName 获取消息类型名
func (tc *TypeConverter) GetMessageTypeName(field *descriptorpb.FieldDescriptorProto) string {
	typeName := field.GetTypeName()
	
	// 检查是否为跨包类型
	if packageAlias, exists := tc.crossPackageImports[typeName]; exists {
		// 移除包名前缀，保留嵌套结构
		parts := strings.Split(typeName, ".")
		var typeNameParts []string
		for i, part := range parts {
			if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
				typeNameParts = parts[i:]
				break
			}
		}
		
		if len(typeNameParts) == 0 {
			typeNameParts = []string{parts[len(parts)-1]}
		}
		
		msgName := strings.Join(typeNameParts, "_")
		return packageAlias + "." + msgName
	}
	
	// 本地类型，移除包名前缀，保留嵌套结构
	parts := strings.Split(typeName, ".")
	// 找到包名结束的位置（通常是第一个大写字母开头的部分）
	var typeNameParts []string
	for i, part := range parts {
		if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
			typeNameParts = parts[i:]
			break
		}
	}
	
	if len(typeNameParts) == 0 {
		// 如果没有找到大写开头的部分，使用最后一个部分
		typeNameParts = []string{parts[len(parts)-1]}
	}
	
	// 将嵌套类型用下划线连接，保持原有格式
	msgName := strings.Join(typeNameParts, "_")
	return msgName
}

// GetEnumTypeName 获取枚举类型名
func (tc *TypeConverter) GetEnumTypeName(field *descriptorpb.FieldDescriptorProto) string {
	typeName := field.GetTypeName()
	
	// 检查是否为跨包类型
	if packageAlias, exists := tc.crossPackageImports[typeName]; exists {
		// 移除包名前缀，保留嵌套结构
		parts := strings.Split(typeName, ".")
		var typeNameParts []string
		for i, part := range parts {
			if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
				typeNameParts = parts[i:]
				break
			}
		}
		
		if len(typeNameParts) == 0 {
			typeNameParts = []string{parts[len(parts)-1]}
		}
		
		enumName := strings.Join(typeNameParts, "_")
		return packageAlias + "." + enumName
	}
	
	// 本地类型，移除包名前缀，保留嵌套结构
	parts := strings.Split(typeName, ".")
	// 找到包名结束的位置（通常是第一个大写字母开头的部分）
	var typeNameParts []string
	for i, part := range parts {
		if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
			typeNameParts = parts[i:]
			break
		}
	}
	
	if len(typeNameParts) == 0 {
		// 如果没有找到大写开头的部分，使用最后一个部分
		typeNameParts = []string{parts[len(parts)-1]}
	}
	
	// 将嵌套类型用下划线连接，保持原有格式
	enumName := strings.Join(typeNameParts, "_")
	return enumName
}

// IsMapEntryType 检查消息是否为 map Entry 类型
func (tc *TypeConverter) IsMapEntryType(message *descriptorpb.DescriptorProto) bool {
	return tc.isMapEntryType(message)
}

// IsMapField 检查字段是否为map类型（公开方法）
func (tc *TypeConverter) IsMapField(field *descriptorpb.FieldDescriptorProto, parentMessage *descriptorpb.DescriptorProto) bool {
	return tc.isMapField(field, parentMessage)
}

// SetCrossPackageImports 设置跨包导入信息
func (tc *TypeConverter) SetCrossPackageImports(imports map[string]string) {
	tc.crossPackageImports = imports
}

// AddCrossPackageImport 添加单个跨包导入
func (tc *TypeConverter) AddCrossPackageImport(typeName, packageAlias string) {
	if tc.crossPackageImports == nil {
		tc.crossPackageImports = make(map[string]string)
	}
	tc.crossPackageImports[typeName] = packageAlias
}

// GetCrossPackageImport 获取跨包导入信息
func (tc *TypeConverter) GetCrossPackageImport(typeName string) (string, bool) {
	if tc.crossPackageImports == nil {
		return "", false
	}
	packageAlias, exists := tc.crossPackageImports[typeName]
	return packageAlias, exists
}