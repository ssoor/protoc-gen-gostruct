package comment

import (
	"strings"

	"github.com/ssoor/protoc-gen-gostruct/internal/constants"
	"google.golang.org/protobuf/types/descriptorpb"
)

// Parser 注释解析器
type Parser struct {
	comments          map[string]string            // 路径到注释的映射
	messageComments   map[string]string            // 消息名到注释的映射
	fieldComments     map[string]map[string]string // 消息名->字段名->注释的映射
	enumComments      map[string]string            // 枚举名到注释的映射
	enumValueComments map[string]map[string]string // 枚举名->值名->注释的映射
}

// NewParser 创建新的注释解析器
func NewParser() *Parser {
	return &Parser{
		comments:          make(map[string]string),
		messageComments:   make(map[string]string),
		fieldComments:     make(map[string]map[string]string),
		enumComments:      make(map[string]string),
		enumValueComments: make(map[string]map[string]string),
	}
}

// LoadComments 从文件描述符加载注释
func (p *Parser) LoadComments(fileDesc *descriptorpb.FileDescriptorProto) {
	if fileDesc.SourceCodeInfo == nil {
		return
	}

	// 处理所有位置的注释
	for _, location := range fileDesc.SourceCodeInfo.Location {
		path := pathToString(location.Path)
		comment := p.extractComment(location)
		if comment != "" {
			p.comments[path] = comment
			p.parseCommentByPath(location.Path, comment, fileDesc)
		}
	}
}

// parseCommentByPath 根据路径解析注释类型
func (p *Parser) parseCommentByPath(path []int32, comment string, fileDesc *descriptorpb.FileDescriptorProto) {
	if len(path) < 2 {
		return
	}

	// 消息类型注释 (path[0] == 4)
	if path[0] == constants.MessageTypeFieldNumber && len(path) == 2 {
		messageIndex := path[1]
		if int(messageIndex) < len(fileDesc.MessageType) {
			messageName := fileDesc.MessageType[messageIndex].GetName()
			p.messageComments[messageName] = comment
		}
	}

	// 字段注释 (path[0] == 4, path[2] == 2)
	if path[0] == constants.MessageTypeFieldNumber && len(path) == 4 && path[2] == constants.FieldFieldNumber {
		messageIndex := path[1]
		fieldIndex := path[3]
		if int(messageIndex) < len(fileDesc.MessageType) {
			message := fileDesc.MessageType[messageIndex]
			if int(fieldIndex) < len(message.Field) {
				messageName := message.GetName()
				fieldName := message.Field[fieldIndex].GetName()
				if p.fieldComments[messageName] == nil {
					p.fieldComments[messageName] = make(map[string]string)
				}
				p.fieldComments[messageName][fieldName] = comment
			}
		}
	}

	// 枚举类型注释 (path[0] == 5)
	if path[0] == constants.EnumTypeFieldNumber && len(path) == 2 {
		enumIndex := path[1]
		if int(enumIndex) < len(fileDesc.EnumType) {
			enumName := fileDesc.EnumType[enumIndex].GetName()
			p.enumComments[enumName] = comment
		}
	}

	// 枚举值注释 (path[0] == 5, path[2] == 2)
	if path[0] == constants.EnumTypeFieldNumber && len(path) == 4 && path[2] == constants.EnumValueFieldNumber {
		enumIndex := path[1]
		valueIndex := path[3]
		if int(enumIndex) < len(fileDesc.EnumType) {
			enum := fileDesc.EnumType[enumIndex]
			if int(valueIndex) < len(enum.Value) {
				enumName := enum.GetName()
				valueName := enum.Value[valueIndex].GetName()
				if p.enumValueComments[enumName] == nil {
					p.enumValueComments[enumName] = make(map[string]string)
				}
				p.enumValueComments[enumName][valueName] = comment
			}
		}
	}
}

// GetMessageComment 获取消息注释
func (p *Parser) GetMessageComment(message *descriptorpb.DescriptorProto) string {
	if message == nil {
		return ""
	}
	comment := p.messageComments[message.GetName()]
	if comment != "" {
		return p.FormatComment(comment, "//")
	}
	return ""
}

// GetFieldComment 获取字段注释
func (p *Parser) GetFieldComment(parentMessage *descriptorpb.DescriptorProto, field *descriptorpb.FieldDescriptorProto) string {
	if parentMessage == nil || field == nil {
		return ""
	}
	messageName := parentMessage.GetName()
	if fieldComments, exists := p.fieldComments[messageName]; exists {
		if comment, found := fieldComments[field.GetName()]; found {
			return p.FormatComment(comment, "//")
		}
	}
	return ""
}

// GetFieldInlineComment 获取字段行内注释
func (p *Parser) GetFieldInlineComment(parentMessage *descriptorpb.DescriptorProto, field *descriptorpb.FieldDescriptorProto) string {
	if parentMessage == nil || field == nil {
		return ""
	}
	messageName := parentMessage.GetName()
	if fieldComments, exists := p.fieldComments[messageName]; exists {
		if comment, found := fieldComments[field.GetName()]; found {
			return p.FormatComment(comment, "//")
		}
	}
	return ""
}

// GetEnumComment 获取枚举注释
func (p *Parser) GetEnumComment(enum *descriptorpb.EnumDescriptorProto) string {
	if enum == nil {
		return ""
	}
	comment := p.enumComments[enum.GetName()]
	if comment != "" {
		return p.FormatComment(comment, "//")
	}
	return ""
}

// GetEnumValueComment 获取枚举值注释
func (p *Parser) GetEnumValueComment(enum *descriptorpb.EnumDescriptorProto, value *descriptorpb.EnumValueDescriptorProto) string {
	if enum == nil || value == nil {
		return ""
	}
	enumName := enum.GetName()
	if valueComments, exists := p.enumValueComments[enumName]; exists {
		if comment, found := valueComments[value.GetName()]; found {
			return p.FormatComment(comment, "//")
		}
	}
	return ""
}

// extractComment 提取注释文本
func (p *Parser) extractComment(location *descriptorpb.SourceCodeInfo_Location) string {
	var comments []string

	// 提取前导注释
	if location.LeadingComments != nil {
		comment := strings.TrimSpace(location.GetLeadingComments())
		if comment != "" {
			comments = append(comments, comment)
		}
	}

	// 提取尾随注释
	if location.TrailingComments != nil {
		comment := strings.TrimSpace(location.GetTrailingComments())
		if comment != "" {
			comments = append(comments, comment)
		}
	}

	// 提取分离的前导注释
	for _, detachedComment := range location.LeadingDetachedComments {
		comment := strings.TrimSpace(detachedComment)
		if comment != "" {
			comments = append(comments, comment)
		}
	}

	if len(comments) == 0 {
		return ""
	}

	// 合并所有注释
	return strings.Join(comments, " ")
}

// FormatComment 格式化注释为Go代码注释
func (p *Parser) FormatComment(comment string, prefix string) string {
	if comment == "" {
		return ""
	}

	// 清理注释内容
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return ""
	}

	// 分割成多行
	lines := strings.Split(comment, "\n")
	var result []string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 移除proto注释标记
		line = strings.TrimPrefix(line, "//")
		line = strings.TrimSpace(line)
		if line != "" {
			result = append(result, prefix+" "+line)
		}
	}

	if len(result) == 0 {
		return ""
	}

	// 确保注释以换行符结尾
	return strings.Join(result, "\n") + "\n"
}

// FormatInlineComment 格式化行内注释
func (p *Parser) FormatInlineComment(comment string) string {
	if comment == "" {
		return ""
	}

	// 清理注释内容
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return ""
	}

	// 移除proto注释标记
	comment = strings.TrimPrefix(comment, "//")
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return ""
	}

	return " // " + comment
}

// pathToString 将路径数组转换为字符串
func pathToString(path []int32) string {
	if len(path) == 0 {
		return ""
	}

	var parts []string
	for _, p := range path {
		parts = append(parts, string(rune('0'+p)))
	}
	return strings.Join(parts, ".")
}

// GetMessagePath 获取消息的路径
func GetMessagePath(messageIndex int32) []int32 {
	return []int32{constants.MessageTypeFieldNumber, messageIndex} // 4 是 message_type 字段的编号
}

// GetNestedMessagePath 获取嵌套消息的路径
func GetNestedMessagePath(parentPath []int32, messageIndex int32) []int32 {
	return append(parentPath, constants.NestedTypeFieldNumber, messageIndex) // 3 是 nested_type 字段的编号
}

// GetEnumPath 获取枚举的路径
func GetEnumPath(enumIndex int32) []int32 {
	return []int32{constants.EnumTypeFieldNumber, enumIndex} // 5 是 enum_type 字段的编号
}

// GetNestedEnumPath 获取嵌套枚举的路径
func GetNestedEnumPath(parentPath []int32, enumIndex int32) []int32 {
	return append(parentPath, constants.EnumTypeFieldNumber, enumIndex) // 4 是 enum_type 字段的编号（在消息中）
}
