package codegen

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	validate "buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go/buf/validate"
	// validate "buf.build/go/protovalidate"
	"github.com/ssoor/protoc-gen-gostruct/internal/alias"
	"github.com/ssoor/protoc-gen-gostruct/internal/comment"
	"github.com/ssoor/protoc-gen-gostruct/internal/config"
	"github.com/ssoor/protoc-gen-gostruct/internal/template"
)

// CodeGenerator 代码生成器
type CodeGenerator struct {
	opts            *config.Options
	templateManager *template.TemplateManager
	aliasManager    *alias.Manager
	allFiles        []*descriptorpb.FileDescriptorProto
	commentParser   *comment.Parser
}

// NewCodeGenerator 创建新的代码生成器
func NewCodeGenerator(opts *config.Options) *CodeGenerator {
	aliasManager := alias.NewManager(opts)
	// 设置用户配置的protobuf包别名
	if opts.PbPackageAlias != "" {
		aliasManager.SetPbPackageAlias(opts.PbPackageAlias)
	}

	return &CodeGenerator{
		opts:            opts,
		templateManager: template.NewTemplateManager(),
		aliasManager:    aliasManager,
		commentParser:   nil,
	}
}

// GenerateFile 生成文件代码
func (cg *CodeGenerator) GenerateFile(file *descriptorpb.FileDescriptorProto) (string, error) {
	// 清空别名管理器
	cg.aliasManager.Clear()

	// 初始化注释解析器
	cg.commentParser = comment.NewParser()
	cg.commentParser.LoadComments(file)

	// 准备包信息
	cg.opts.PreparePackageInfo(file)

	// 收集导入
	cg.collectImports(file)

	var content strings.Builder
	// content.WriteString(header)
	// content.WriteString("\n")

	// 生成枚举
	for _, enum := range file.EnumType {
		enumCode, err := cg.generateEnum(enum, file)
		if err != nil {
			return "", fmt.Errorf("failed to generate enum %s: %v", enum.GetName(), err)
		}
		content.WriteString(enumCode)
		content.WriteString("\n")
	}

	// 生成消息
	for _, message := range file.MessageType {
		messageCode, err := cg.generateMessage(message, file)
		if err != nil {
			return "", fmt.Errorf("failed to generate message %s: %v", message.GetName(), err)
		}
		content.WriteString(messageCode)
		content.WriteString("\n")
	}

	// 生成文件头
	fileData := template.FileData{
		PackageName: cg.opts.GetGoPackageName(file),
		Imports:     cg.aliasManager.GetImports(),
	}

	header, err := cg.templateManager.Execute("file_header", fileData)
	if err != nil {
		return "", fmt.Errorf("failed to generate file header: %v", err)
	}

	return header + "\n" + content.String(), nil
}

// collectImports 收集导入
func (cg *CodeGenerator) collectImports(file *descriptorpb.FileDescriptorProto) {
	for _, message := range file.MessageType {
		for _, field := range message.Field {
			if field.GetTypeName() == ".google.protobuf.Timestamp" {
				cg.aliasManager.AddImport(alias.ImportTime)
			}
		}
	}
	// 如果文件包含枚举，总是需要导入fmt包（用于String方法）
	if cg.fileHasEnums(file) {
		cg.aliasManager.AddImport(alias.ImportFmt)
	}

	// 确定是否需要为当前文件导入 protobuf 包
	needsCurrentFilePbImport := false
	if cg.opts.GenerateConvert {
		// 检查消息
		for _, msg := range file.MessageType {
			if cg.messageHasFields(msg) {
				needsCurrentFilePbImport = true
				break
			}
		}
		// 检查枚举（包括嵌套枚举）
		if !needsCurrentFilePbImport && cg.fileHasEnums(file) {
			needsCurrentFilePbImport = true
		}
	}

	// 如果需要，添加当前文件的 protobuf 导入
	if needsCurrentFilePbImport {
		importPath := cg.opts.GetProtobufImportPath(file)
		if importPath != "" {
			importPath = strings.Trim(importPath, `"`)
			pbAlias := cg.aliasManager.GetProtobufAlias(file, "")
			cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, importPath), pbAlias)
		}
	}

	// 只收集当前文件中消息的导入
	for _, message := range file.MessageType {
		cg.collectMessageImports(message, file)
	}
}

// collectMessageImports 收集消息的导入
func (cg *CodeGenerator) collectMessageImports(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) {
	// 注意：结构体字段的跨包导入由resolveCrossPackageType方法处理
	// 这里只处理转换函数需要的protobuf包导入
	if cg.opts.GenerateConvert {
		for _, field := range message.Field {
			if fieldType := field.GetTypeName(); fieldType != "" {
				cg.addCrossPackageImportIfNeeded(fieldType, file)
			}
		}
	}

	for _, nested := range message.NestedType {
		if !cg.isMapEntryType(nested) {
			cg.collectMessageImports(nested, file)
		}
	}
}

// addCrossPackageImportIfNeeded 如果需要则添加跨包导入
func (cg *CodeGenerator) addCrossPackageImportIfNeeded(typeName string, currentFile *descriptorpb.FileDescriptorProto) {
	if !cg.needsCrossFileImport(typeName, currentFile) {
		return
	}

	// 跳过 google.protobuf 内置类型，这些类型由专门的处理逻辑处理
	if strings.Contains(typeName, "google.protobuf") {
		return
	}

	// 查找定义该类型的文件
	targetFile := cg.findFileByType(typeName)
	if targetFile == nil {
		return
	}

	// 如果目标文件与当前文件在同一个 Go 包中，则不添加导入
	if cg.opts.GetGoPackageName(targetFile) == cg.opts.GetGoPackageName(currentFile) {
		return
	}

	// 只添加工具生成包的导入（用于New*和ToPB方法）
	goImportPath := cg.opts.GetOutputPackage(targetFile)
	if goImportPath != "" {
		// 使用包名作为别名
		goPackageName := cg.opts.GetGoPackageName(targetFile)
		cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, goImportPath), goPackageName)
	}
}

// needsCrossFileImport 检查是否需要跨文件导入
func (cg *CodeGenerator) needsCrossFileImport(typeName string, currentFile *descriptorpb.FileDescriptorProto) bool {
	// 检查类型是否在当前文件中定义
	return !cg.isTypeDefinedInFile(typeName, currentFile)
}

// isTypeDefinedInFile 检查类型是否在文件中定义
func (cg *CodeGenerator) isTypeDefinedInFile(typeName string, file *descriptorpb.FileDescriptorProto) bool {
	typeName = strings.TrimPrefix(typeName, ".")

	for _, message := range file.MessageType {
		if cg.isTypeDefinedInMessage(typeName, message, file.GetPackage()) {
			return true
		}
	}

	for _, enum := range file.EnumType {
		if typeName == file.GetPackage()+"."+enum.GetName() {
			return true
		}
	}

	return false
}

// isTypeDefinedInMessage 检查类型是否在消息中定义
func (cg *CodeGenerator) isTypeDefinedInMessage(typeName string, message *descriptorpb.DescriptorProto, packageName string) bool {
	fullName := packageName + "." + message.GetName()
	if typeName == fullName {
		return true
	}

	for _, nested := range message.NestedType {
		if cg.isTypeDefinedInMessage(typeName, nested, fullName) {
			return true
		}
	}

	for _, enum := range message.EnumType {
		if typeName == fullName+"."+enum.GetName() {
			return true
		}
	}

	return false
}

// findFileByType 根据类型名查找文件
func (cg *CodeGenerator) findFileByType(typeName string) *descriptorpb.FileDescriptorProto {
	// 移除前导点
	typeName = strings.TrimPrefix(typeName, ".")

	// 遍历所有文件查找类型定义
	for _, file := range cg.allFiles {
		if cg.isTypeDefinedInFile(typeName, file) {
			return file
		}
	}
	return nil
}

// findMessageContainingFieldInMessage 在消息及其嵌套消息中查找包含指定字段的消息
func (cg *CodeGenerator) findMessageContainingFieldInMessage(message *descriptorpb.DescriptorProto, targetField *descriptorpb.FieldDescriptorProto) *descriptorpb.DescriptorProto {
	for _, field := range message.Field {
		// 比较字段名称和编号来确定是否是同一个字段
		if field.GetName() == targetField.GetName() && field.GetNumber() == targetField.GetNumber() {
			return message
		}
	}

	for _, nested := range message.NestedType {
		if found := cg.findMessageContainingFieldInMessage(nested, targetField); found != nil {
			return found
		}
	}

	return nil
}

// SetAllFiles 设置所有文件引用（用于跨包导入）
func (cg *CodeGenerator) SetAllFiles(files []*descriptorpb.FileDescriptorProto) {
	cg.allFiles = files
}

// messageHasFields 检查消息（或其任何嵌套消息）是否包含字段
func (cg *CodeGenerator) messageHasFields(message *descriptorpb.DescriptorProto) bool {
	if len(message.Field) > 0 {
		return true
	}
	for _, nested := range message.NestedType {
		if !cg.isMapEntryType(nested) {
			if cg.messageHasFields(nested) {
				return true
			}
		}
	}
	return false
}

// fileHasEnums 检查文件是否包含任何枚举（包括嵌套枚举）
func (cg *CodeGenerator) fileHasEnums(file *descriptorpb.FileDescriptorProto) bool {
	// 检查文件级别的枚举
	if len(file.EnumType) > 0 {
		return true
	}
	// 检查消息中的嵌套枚举
	for _, message := range file.MessageType {
		if cg.messageHasEnums(message) {
			return true
		}
	}
	return false
}

// messageHasEnums 检查消息（或其任何嵌套消息）是否包含枚举
func (cg *CodeGenerator) messageHasEnums(message *descriptorpb.DescriptorProto) bool {
	if len(message.EnumType) > 0 {
		return true
	}
	for _, nested := range message.NestedType {
		if !cg.isMapEntryType(nested) {
			if cg.messageHasEnums(nested) {
				return true
			}
		}
	}
	return false
}

// extractPackageNameFromPath 从路径提取包名
func (cg *CodeGenerator) extractPackageNameFromPath(importPath string, pb bool) string {
	parts := strings.Split(importPath, "/")
	if len(parts) > 0 {
		if pb {
			return parts[len(parts)-1] + "pb"
		}
		return parts[len(parts)-1]
	}
	return "pkg"
}

// isMapEntryType 检查是否为map entry类型
func (cg *CodeGenerator) isMapEntryType(message *descriptorpb.DescriptorProto) bool {
	if message == nil {
		return false
	}

	// 检查是否有map_entry选项
	if message.GetOptions() != nil && message.GetOptions().GetMapEntry() {
		return true
	}

	// 检查字段结构是否符合map entry模式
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

// generateEnum 生成枚举代码
func (cg *CodeGenerator) generateEnum(enum *descriptorpb.EnumDescriptorProto, file *descriptorpb.FileDescriptorProto) (string, error) {
	var finalCode strings.Builder

	// 如果需要，生成枚举定义
	if cg.opts.GenerateStruct {
		// 准备枚举数据
		enumData, err := cg.prepareEnumData(enum, file)
		if err != nil {
			return "", err
		}

		// 生成枚举定义
		enumCode, err := cg.templateManager.Execute("enum", enumData)
		if err != nil {
			return "", err
		}
		finalCode.WriteString(enumCode)
	}

	// 如果需要，生成转换函数
	if cg.opts.GenerateConvert {
		enumConvertCode, err := cg.generateEnumConvertFunctions(enum, file)
		if err != nil {
			return "", err
		}
		finalCode.WriteString(enumConvertCode)
	}

	return finalCode.String(), nil
}

// generateMessage 生成消息代码
func (cg *CodeGenerator) generateMessage(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) (string, error) {
	if cg.isMapEntryType(message) {
		return "", nil // 跳过map entry的生成
	}

	var finalCode strings.Builder
	// 首先生成嵌套的枚举类型
	for _, nestedEnum := range message.EnumType {
		enumCode, err := cg.generateEnum(nestedEnum, file)
		if err != nil {
			return "", fmt.Errorf("failed to generate nested enum %s: %v", nestedEnum.GetName(), err)
		}
		finalCode.WriteString(enumCode)
		finalCode.WriteString("\n")
	}

	// 如果需要，生成结构体定义
	if cg.opts.GenerateStruct {
		// 准备结构体数据
		structData, err := cg.prepareStructData(message, file)
		if err != nil {
			return "", err
		}

		// 生成结构体定义
		structCode, err := cg.templateManager.Execute("struct", structData)
		if err != nil {
			return "", err
		}
		finalCode.WriteString(structCode)
		finalCode.WriteString("\n")
	}

	oneofCode, err := cg.generateOneOfFields(message, file)
	if err != nil {
		return "", err
	}
	finalCode.WriteString(strings.Join(oneofCode, "\n"))

	// 如果需要，生成转换函数
	if cg.opts.GenerateConvert {
		convertCode, err := cg.generateConvertFunctions(message, file)
		if err != nil {
			return "", err
		}
		finalCode.WriteString(convertCode)
	}

	// 递归处理嵌套消息类型
	for _, nested := range message.NestedType {
		nestedCode, err := cg.generateMessage(nested, file)
		if err != nil {
			return "", err
		}
		finalCode.WriteString(nestedCode)
	}

	return finalCode.String(), nil
}

// prepareEnumData 准备枚举模板数据
func (cg *CodeGenerator) prepareEnumData(enum *descriptorpb.EnumDescriptorProto, file *descriptorpb.FileDescriptorProto) (*template.EnumData, error) {
	values := make([]template.EnumValueData, len(enum.GetValue()))
	for i, value := range enum.GetValue() {
		values[i] = template.EnumValueData{
			Name:         cg.getEnumName(enum, value),
			OriginalName: value.GetName(),
			Value:        value.GetNumber(),
		}
	}

	return &template.EnumData{
		Name:    enum.GetName(),
		Comment: cg.formatComment(enum.GetOptions().GetDeprecated(), "enum", enum.GetName()),
		Values:  values,
	}, nil
}

// generateEnumConvertFunctions 生成枚举的转换函数
func (cg *CodeGenerator) generateEnumConvertFunctions(enum *descriptorpb.EnumDescriptorProto, file *descriptorpb.FileDescriptorProto) (string, error) {
	pbEnumName := cg.getProtobufEnumName(enum, file)
	data := &template.EnumConvertData{
		EnumName:       enum.GetName(),
		PbEnumName:     pbEnumName,
		PbPackageAlias: cg.aliasManager.GetProtobufAlias(file, ""),
	}
	return cg.templateManager.Execute("enum_convert", data)
}

// prepareStructData 准备结构体模板数据
func (cg *CodeGenerator) prepareStructData(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) (*template.StructData, error) {
	fields, err := cg.generateFields(message, file)
	if err != nil {
		return nil, err
	}

	return &template.StructData{
		Name:    message.GetName(),
		Comment: cg.commentParser.GetMessageComment(message),
		Fields:  fields,
	}, nil
}

// generateFields 生成消息的字段数据
func (cg *CodeGenerator) generateFields(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) ([]template.FieldData, error) {
	var fields []template.FieldData
	skipOneof := map[int32]bool{}
	for _, field := range message.GetField() {
		// if xx, err := getFieldValidationRules(field); err == nil {
		// }

		var rule *validate.FieldRules
		if ext := proto.GetExtension(field.Options, validate.E_Field); ext != nil {
			rule = ext.(*validate.FieldRules)
		}

		// 跳过真正的oneof字段，但保留proto3 optional字段（synthetic oneof）
		if field.OneofIndex != nil {
			if cg.fieldIsRealOneof(message, field) {
				continue
			}
			skipOneof[*field.OneofIndex] = true
		}
		goType, err := cg.getGoTypeWithMessage(field, file, message)
		if err != nil {
			return nil, err
		}
		var commentStr, inlineCommentStr string
		cmt := cg.commentParser.GetFieldComment(message, field)
		if cmt != "" {
			commentStr = strings.TrimSpace(cmt)
		}
		icmt := cg.commentParser.GetFieldInlineComment(message, field)
		if icmt != "" {
			inlineCommentStr = strings.TrimSpace(icmt)
		}
		fields = append(fields, template.FieldData{
			Name:          cg.getFieldName(field),
			Type:          goType,
			Tag:           cg.getFieldTag(field, rule),
			Comment:       commentStr,
			InlineComment: inlineCommentStr,
			Required:      rule.GetRequired(),
		})
	}

	for i, oneof := range message.OneofDecl {
		if !cg.isRealOneof(message, int32(i)) {
			continue
		}

		fields = append(fields, template.FieldData{
			Name: cg.getOneofFieldName(oneof),
			Type: cg.getOneofName(message, oneof),
			Tag:  fmt.Sprintf("`json:\"%s,omitempty\"`", oneof.GetName()),
		})
	}

	return fields, nil
}

// generateOneOfFields 生成 oneof 字段
func (cg *CodeGenerator) generateOneOfFields(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) ([]string, error) {
	var oneofCode []string
	for i, oneof := range message.OneofDecl {
		// 只为真正的oneof生成接口和结构体
		if !cg.isRealOneof(message, int32(i)) {
			continue
		}

		oneofName := cg.getOneofName(message, oneof)

		// 添加 oneof 接口定义
		oneofCode = append(oneofCode, fmt.Sprintf("type %s interface { is%s() }", oneofName, oneofName))

		for _, field := range message.Field {
			if field.OneofIndex != nil && *field.OneofIndex == int32(i) {
				oneofFieldStructName := cg.getOneofFieldStructName(message, field)
				oneofFieldType, err := cg.getGoType(field, file)
				if err != nil {
					return nil, err
				}
				// 添加 oneof 字段结构体定义
				oneofCode = append(oneofCode, fmt.Sprintf("type %s struct { %s %s }", oneofFieldStructName, cg.getFieldName(field), oneofFieldType))
				// 添加 is 方法实现
				oneofCode = append(oneofCode, fmt.Sprintf("func (*%s) is%s() {}", oneofFieldStructName, oneofName))
			}
		}
	}
	return oneofCode, nil
}

// generateConvertFunctions 生成转换函数
func (cg *CodeGenerator) generateConvertFunctions(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) (string, error) {
	pbMessageName := cg.getProtobufMessageName(message, file)
	toDomainFields := make([]template.FieldConversionData, 0, len(message.GetField()))
	toPbFields := make([]template.FieldConversionData, 0, len(message.GetField()))

	for _, field := range message.GetField() {
		// 跳过真正的oneof字段，但保留proto3 optional字段（synthetic oneof）
		if cg.fieldIsRealOneof(message, field) {
			continue
		}
		toDomain, err := cg.generateToDomainConversionWithMessage(field, file, message)
		if err != nil {
			return "", err
		}
		toPb, err := cg.generateToPbConversionWithMessage(field, file, message)
		if err != nil {
			return "", err
		}
		fieldName := cg.getFieldName(field)
		toDomainFields = append(toDomainFields, template.FieldConversionData{
			Name:       fieldName,
			Conversion: toDomain,
			Assignment: fmt.Sprintf("result.%s = %s", fieldName, toDomain),
		})
		toPbFields = append(toPbFields, template.FieldConversionData{
			Name:       fieldName,
			Conversion: toPb,
			Assignment: fmt.Sprintf("result.%s = %s", fieldName, toPb),
		})
	}

	pbPackageAlias := cg.aliasManager.GetAlias(cg.opts.GetProtobufImportPath(file))

	for i, oneof := range message.OneofDecl {
		// 只为真正的oneof生成转换逻辑
		if !cg.isRealOneof(message, int32(i)) {
			continue
		}

		oneofFieldName := cg.getOneofFieldName(oneof)
		oneofInterfaceName := cg.getOneofName(message, oneof)
		pbOneofFieldName := cg.toCamelCase(oneof.GetName())

		// ToDomain conversion for oneof
		var toDomainSwitch strings.Builder
		toDomainSwitch.WriteString(fmt.Sprintf(`func() %s {
`, oneofInterfaceName))
		toDomainSwitch.WriteString(fmt.Sprintf(`if pb.Get%s() == nil { return nil }
`, pbOneofFieldName))
		toDomainSwitch.WriteString(fmt.Sprintf(`switch x := pb.Get%s().(type) {`+"\n", pbOneofFieldName))
		for _, field := range message.Field {
			if field.OneofIndex != nil && *field.OneofIndex == int32(i) {
				pbFieldStructName := fmt.Sprintf("%s.%s_%s", pbPackageAlias, cg.getProtobufMessageName(message, file), cg.getFieldName(field))
				domainFieldStructName := cg.getOneofFieldStructName(message, field)
				domainFieldName := cg.getFieldName(field)
				innerConversion, err := cg.generateInnerToDomainConversion(field, file, "x."+domainFieldName)
				if err != nil {
					return "", err
				}
				toDomainSwitch.WriteString(fmt.Sprintf(`case *%s:
	return &%s{%s: %s}`+"\n", pbFieldStructName, domainFieldStructName, domainFieldName, innerConversion))
			}
		}
		toDomainSwitch.WriteString(`}
return nil
}()`)
		toDomainFields = append(toDomainFields, template.FieldConversionData{
			Name:       oneofFieldName,
			Conversion: toDomainSwitch.String(),
			Assignment: fmt.Sprintf("result.%s = %s", oneofFieldName, toDomainSwitch.String()),
		})

		// ToPb conversion for oneof - use interface{} since the oneof interface is not exported
		var toPbSwitch strings.Builder
		// Generate a helper function that returns interface{} to avoid unexported type issues
		toPbSwitch.WriteString(fmt.Sprintf(`func() interface{} {
			if p.%s == nil {
				return nil
			}
			switch x := p.%s.(type) {
`, oneofFieldName, oneofFieldName))
		for _, field := range message.Field {
			if field.OneofIndex != nil && *field.OneofIndex == int32(i) {
				pbFieldStructName := fmt.Sprintf("%s.%s_%s", pbPackageAlias, pbMessageName, cg.getFieldName(field))
				domainFieldStructName := cg.getOneofFieldStructName(message, field)
				domainFieldName := cg.getFieldName(field)
				innerConversion, err := cg.generateInnerToPbConversion(field, file, "x."+domainFieldName)
				if err != nil {
					return "", err
				}
				toPbSwitch.WriteString(fmt.Sprintf(`		case *%s:
			return &%s{%s: %s}
`, domainFieldStructName, pbFieldStructName, domainFieldName, innerConversion))
			}
		}
		toPbSwitch.WriteString(`		}
		return nil
	}()`)
		// For oneof fields, use direct assignment to avoid interface type issues
		// Generate the switch statement for assignment
		var oneofAssignment strings.Builder
		oneofAssignment.WriteString(fmt.Sprintf(`if p.%s != nil {
`, oneofFieldName))
		oneofAssignment.WriteString(fmt.Sprintf(`		switch x := p.%s.(type) {
`, oneofFieldName))
		for _, field := range message.Field {
			if field.OneofIndex != nil && *field.OneofIndex == int32(i) {
				pbFieldStructName := fmt.Sprintf("%s.%s_%s", pbPackageAlias, pbMessageName, cg.getFieldName(field))
				domainFieldStructName := cg.getOneofFieldStructName(message, field)
				domainFieldName := cg.getFieldName(field)
				innerConversion, err := cg.generateInnerToPbConversion(field, file, "x."+domainFieldName)
				if err != nil {
					return "", err
				}
				oneofAssignment.WriteString(fmt.Sprintf(`		case *%s:
			result.%s = &%s{%s: %s}
`, domainFieldStructName, pbOneofFieldName, pbFieldStructName, domainFieldName, innerConversion))
			}
		}
		oneofAssignment.WriteString(`		}
	}`)
		toPbFields = append(toPbFields, template.FieldConversionData{
			Name:       pbOneofFieldName,
			Conversion: "", // 不使用Conversion，直接使用Assignment
			Assignment: oneofAssignment.String(),
		})
	}

	alias := ""
	newFuncData := &template.FunctionData{
		StructPackage:    alias,
		StructName:       message.GetName(),
		PbTypeName:       pbMessageName,
		PbPackageAlias:   pbPackageAlias,
		FieldConversions: toDomainFields,
	}

	toPbFuncData := &template.FunctionData{
		StructPackage:    alias,
		StructName:       message.GetName(),
		PbTypeName:       pbMessageName,
		PbPackageAlias:   pbPackageAlias,
		FieldConversions: toPbFields,
	}

	var builder strings.Builder
	newFunc, err := cg.templateManager.Execute("new_function", newFuncData)
	if err != nil {
		return "", err
	}
	builder.WriteString(newFunc)

	toPbFunc, err := cg.templateManager.Execute("topb_function", toPbFuncData)
	if err != nil {
		return "", err
	}
	builder.WriteString(toPbFunc)

	return builder.String(), nil
}

// getEnumName 获取枚举值名称
func (cg *CodeGenerator) getEnumName(enum *descriptorpb.EnumDescriptorProto, value *descriptorpb.EnumValueDescriptorProto) string {
	return enum.GetName() + "_" + value.GetName()
}

// formatComment 格式化注释
func (cg *CodeGenerator) formatComment(deprecated bool, kind, name string) string {
	if deprecated {
		return fmt.Sprintf("Deprecated: %s %s", kind, name)
	}
	return fmt.Sprintf("%s %s", kind, name)
}

// getProtobufEnumName 获取protobuf枚举名称
func (cg *CodeGenerator) getProtobufEnumName(enum *descriptorpb.EnumDescriptorProto, file *descriptorpb.FileDescriptorProto) string {
	// 查找枚举的父消息
	parentMessage := cg.findParentMessage(enum, file)
	if parentMessage != nil {
		// 嵌套枚举：ParentMessage_EnumName
		return parentMessage.GetName() + "_" + enum.GetName()
	}
	// 顶级枚举
	return enum.GetName()
}

// findParentMessage 查找枚举的父消息
func (cg *CodeGenerator) findParentMessage(enum *descriptorpb.EnumDescriptorProto, file *descriptorpb.FileDescriptorProto) *descriptorpb.DescriptorProto {
	// 递归查找所有消息中的嵌套枚举
	for _, message := range file.GetMessageType() {
		if parent := cg.findParentMessageRecursive(enum, message); parent != nil {
			return parent
		}
	}
	return nil
}

// findParentMessageRecursive 递归查找枚举的父消息
func (cg *CodeGenerator) findParentMessageRecursive(enum *descriptorpb.EnumDescriptorProto, message *descriptorpb.DescriptorProto) *descriptorpb.DescriptorProto {
	// 检查当前消息的直接枚举
	for _, nestedEnum := range message.GetEnumType() {
		if nestedEnum == enum {
			return message
		}
	}

	// 递归检查嵌套消息
	for _, nestedMessage := range message.GetNestedType() {
		if parent := cg.findParentMessageRecursive(enum, nestedMessage); parent != nil {
			return parent
		}
	}

	return nil
}

// findParentMessageForMessage 查找消息的父消息
func (cg *CodeGenerator) findParentMessageForMessage(target *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) *descriptorpb.DescriptorProto {
	// 递归查找所有消息中的嵌套消息
	for _, message := range file.GetMessageType() {
		if parent := cg.findParentMessageForMessageRecursive(target, message); parent != nil {
			return parent
		}
	}
	return nil
}

// findParentMessageForMessageRecursive 递归查找消息的父消息
func (cg *CodeGenerator) findParentMessageForMessageRecursive(target *descriptorpb.DescriptorProto, message *descriptorpb.DescriptorProto) *descriptorpb.DescriptorProto {
	// 检查当前消息的直接嵌套消息
	for _, nestedMessage := range message.GetNestedType() {
		if nestedMessage == target {
			return message
		}
	}

	// 递归检查嵌套消息
	for _, nestedMessage := range message.GetNestedType() {
		if parent := cg.findParentMessageForMessageRecursive(target, nestedMessage); parent != nil {
			return parent
		}
	}

	return nil
}

// getProtobufMessageName 获取protobuf消息名称
func (cg *CodeGenerator) getProtobufMessageName(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) string {
	// 构建完整的消息名称路径
	var nameParts []string
	current := message

	// 从当前消息向上查找，构建名称路径
	for current != nil {
		nameParts = append([]string{current.GetName()}, nameParts...)
		current = cg.findParentMessageForMessage(current, file)
	}

	// 用下划线连接所有部分
	return strings.Join(nameParts, "_")
}

// getFieldName 获取字段名
func (cg *CodeGenerator) getFieldName(field *descriptorpb.FieldDescriptorProto) string {
	return cg.toCamelCase(field.GetName())
}

// isRealOneof 判断是否为真正的oneof字段（而非proto3 optional的synthetic oneof）
func (cg *CodeGenerator) isRealOneof(message *descriptorpb.DescriptorProto, oneofIndex int32) bool {
	// 计算该index中有多少个字段
	fieldCount := 0
	for _, f := range message.GetField() {
		if f.OneofIndex != nil && *f.OneofIndex == oneofIndex {
			fieldCount++
		}
	}

	// 如果oneof只有一个字段，通常是proto3 optional（synthetic oneof）
	// 如果有多个字段，则是真正的oneof
	return fieldCount > 1
}

// fieldIsRealOneof 判断是否为真正的oneof字段（而非proto3 optional的synthetic oneof）
func (cg *CodeGenerator) fieldIsRealOneof(message *descriptorpb.DescriptorProto, field *descriptorpb.FieldDescriptorProto) bool {
	if field.OneofIndex == nil {
		return false
	}

	return cg.isRealOneof(message, *field.OneofIndex)
}

// getOneofName 获取oneof接口名称
func (cg *CodeGenerator) getOneofName(message *descriptorpb.DescriptorProto, oneof *descriptorpb.OneofDescriptorProto) string {
	return message.GetName() + "_" + cg.toCamelCase(oneof.GetName())
}

// getOneofFieldName 获取 oneof 字段名
func (cg *CodeGenerator) getOneofFieldName(oneof *descriptorpb.OneofDescriptorProto) string {
	return cg.toCamelCase(oneof.GetName())
}

// getOneofFieldStructName 获取 oneof 字段结构体名称
func (cg *CodeGenerator) getOneofFieldStructName(message *descriptorpb.DescriptorProto, field *descriptorpb.FieldDescriptorProto) string {
	return message.GetName() + "_" + cg.getFieldName(field)
}

// generateToDomainConversionWithMessage 生成从protobuf到领域模型的转换逻辑（带消息上下文）
func (cg *CodeGenerator) generateToDomainConversionWithMessage(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto) (string, error) {
	fieldName := cg.getFieldName(field)
	// 只有真正的oneof字段才跳过，proto3 optional字段（synthetic oneof）需要正常处理
	if message != nil && cg.fieldIsRealOneof(message, field) {
		return "nil", nil
	}

	if cg.isMapField(field) {
		return cg.generateMapToDomainConversion(field, file, fieldName)
	}

	if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return cg.generateRepeatedToDomainConversion(field, file, fieldName)
	}

	x := xxx{cg: cg}
	if x.Check(field, file, message) {
		return x.ToDomainConversion(field, file, message, fmt.Sprintf("pb.Get%s()", fieldName))
	}

	if field.GetTypeName() != "" {
		// Handle google.protobuf.Any and google.protobuf.Struct - these are already protobuf types
		if field.GetTypeName() == ".google.protobuf.Any" || field.GetTypeName() == ".google.protobuf.Struct" {
			return fmt.Sprintf("pb.Get%s()", fieldName), nil
		}
		// Handle wrapper types - these are already protobuf types
		if strings.Contains(field.GetTypeName(), "google.protobuf.") &&
			(strings.Contains(field.GetTypeName(), "Value") || strings.Contains(field.GetTypeName(), "Empty")) {
			return fmt.Sprintf("pb.Get%s()", fieldName), nil
		}
		// Enums are not pointers and have a different conversion function
		if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
			resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s(pb.Get%s())", resolvedType, fieldName), nil
		}
		// For message types, resolve cross-package references
		resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
		if err != nil {
			return "", err
		}
		baseType := cg.baseTypeName(resolvedType)
		// Check if this is a cross-package reference and add package prefix for New* function
		targetFile := cg.findFileByType(field.GetTypeName())
		if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// Use tool-generated package for New* methods
			goImportPath := cg.opts.GetOutputPackage(targetFile)
			goAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, goImportPath), cg.opts.GetGoPackageName(targetFile))
			if goAlias != "" {
				return fmt.Sprintf("%s.New%s(pb.Get%s())", goAlias, baseType, fieldName), nil
			}
		}
		return fmt.Sprintf("New%s(pb.Get%s())", baseType, fieldName), nil
	}

	if field.OneofIndex != nil && !cg.fieldIsRealOneof(message, field) {
		return fmt.Sprintf("pb.%s", fieldName), nil
	}

	return fmt.Sprintf("pb.Get%s()", fieldName), nil
}

// generateToPbConversionWithMessage 生成从领域模型到protobuf的转换逻辑（带消息上下文）
func (cg *CodeGenerator) generateToPbConversionWithMessage(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto) (string, error) {
	fieldName := cg.getFieldName(field)
	// 只有真正的oneof字段才跳过，proto3 optional字段（synthetic oneof）需要正常处理
	if message != nil && cg.fieldIsRealOneof(message, field) {
		return "nil", nil
	}

	if cg.isMapField(field) {
		return cg.generateMapToPbConversion(field, file, fieldName)
	}

	if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return cg.generateRepeatedToPbConversion(field, file, fieldName)
	}

	x := xxx{cg: cg}
	if x.Check(field, file, message) {
		return x.ToPbConversion(field, file, message, fmt.Sprintf("p.%s", fieldName))
	}

	if field.GetTypeName() != "" {
		// Handle google.protobuf.Any and google.protobuf.Struct - these are already protobuf types
		if field.GetTypeName() == ".google.protobuf.Any" || field.GetTypeName() == ".google.protobuf.Struct" {
			return fmt.Sprintf("p.%s", fieldName), nil
		}
		// Handle wrapper types - these are already protobuf types
		if strings.Contains(field.GetTypeName(), "google.protobuf.") &&
			(strings.Contains(field.GetTypeName(), "Value") || strings.Contains(field.GetTypeName(), "Empty")) {
			return fmt.Sprintf("p.%s", fieldName), nil
		}
		// Enums are not pointers and have a different conversion function
		if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
			// For enum types, we need to get the protobuf enum type with package prefix
			// targetFile := cg.findFileByType(field.GetTypeName())
			// if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// 	importPath := cg.opts.GetProtobufImportPath(targetFile)
			// 	alias := cg.aliasManager.GetAlias(importPath)
			// 	if alias == "" {
			// 		alias = cg.aliasManager.AddImport(importPath, "")
			// 	}
			// 	if alias != "" {
			// 		return fmt.Sprintf("%s.%s(p.%s)", alias, cg.baseTypeName(field.GetTypeName()), fieldName), nil
			// 	}
			// }
			// return fmt.Sprintf("%s(p.%s)", cg.baseTypeName(field.GetTypeName()), fieldName), nil
			return fmt.Sprintf("p.%s.ToPB()", fieldName), nil
		}
		return fmt.Sprintf("p.%s.ToPB()", fieldName), nil
	}

	// proto3 optional字段需要处理
	// if field.OneofIndex != nil && !cg.fieldIsRealOneof(message, field) {
	// 	return fmt.Sprintf("&p.%s", fieldName), nil
	// }
	return fmt.Sprintf("p.%s", fieldName), nil
}

// isMapField 检查字段是否为 map
func (cg *CodeGenerator) isMapField(field *descriptorpb.FieldDescriptorProto) bool {
	if field.GetType() != descriptorpb.FieldDescriptorProto_TYPE_MESSAGE ||
		field.GetLabel() != descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return false
	}

	message := cg.findMessage(field.GetTypeName())
	if message == nil {
		return false
	}

	return cg.isMapEntryType(message)
}

// isMapFieldInMessage 检查字段是否为map字段（在特定父消息中查找）
func (cg *CodeGenerator) isMapFieldInMessage(field *descriptorpb.FieldDescriptorProto, parentMessage *descriptorpb.DescriptorProto) bool {
	if field.GetType() != descriptorpb.FieldDescriptorProto_TYPE_MESSAGE ||
		field.GetLabel() != descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return false
	}

	// 从类型名称中提取entry类型名
	typeName := field.GetTypeName()
	parts := strings.Split(typeName, ".")
	entryTypeName := parts[len(parts)-1]

	// 在父消息的嵌套类型中查找map entry
	for _, nested := range parentMessage.NestedType {
		if nested.GetName() == entryTypeName {
			return cg.isMapEntryType(nested)
		}
	}

	return false
}

// findMessage 查找消息定义
func (cg *CodeGenerator) findMessage(typeName string) *descriptorpb.DescriptorProto {
	for _, file := range cg.allFiles {
		for _, msg := range file.MessageType {
			if foundMsg := cg.findNestedMessage(msg, typeName, file.GetPackage()); foundMsg != nil {
				return foundMsg
			}
		}
	}
	return nil
}

// findNestedMessage 查找嵌套消息
func (cg *CodeGenerator) findNestedMessage(message *descriptorpb.DescriptorProto, typeName, packageName string) *descriptorpb.DescriptorProto {
	currentName := packageName + "." + message.GetName()
	// 移除类型名称前的点号进行比较
	cleanTypeName := strings.TrimPrefix(typeName, ".")
	if currentName == cleanTypeName {
		return message
	}

	for _, nested := range message.NestedType {
		if found := cg.findNestedMessage(nested, typeName, currentName); found != nil {
			return found
		}
	}

	return nil
}

// generateMapToDomainConversion 生成 map 到领域模型的转换
func (cg *CodeGenerator) generateMapToDomainConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, fieldName string) (string, error) {
	mapEntry := cg.findMessage(field.GetTypeName())
	keyType, _ := cg.getGoType(mapEntry.Field[0], file)
	valueType, _ := cg.getGoType(mapEntry.Field[1], file)

	// Generate value conversion logic
	valueConversion := "v"
	valueField := mapEntry.Field[1] // map value field
	if valueField.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
		resolvedType, err := cg.resolveCrossPackageType(valueField.GetTypeName(), file)
		if err != nil {
			return "", err
		}
		baseType := cg.baseTypeName(resolvedType)
		// Check if this is a cross-package reference
		targetFile := cg.findFileByType(valueField.GetTypeName())
		if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// Use tool-generated package for New* methods
			goImportPath := cg.opts.GetOutputPackage(targetFile)
			goAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, goImportPath), cg.opts.GetGoPackageName(targetFile))
			if goAlias != "" {
				valueConversion = fmt.Sprintf("%s.New%s(v)", goAlias, baseType)
			} else {
				valueConversion = fmt.Sprintf("New%s(v)", baseType)
			}
		} else {
			valueConversion = fmt.Sprintf("New%s(v)", baseType)
		}
	} else if valueField.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
		resolvedType, err := cg.resolveCrossPackageType(valueField.GetTypeName(), file)
		if err != nil {
			return "", err
		}
		valueConversion = fmt.Sprintf("%s(v)", resolvedType)
	}

	return fmt.Sprintf(`func() map[%s]%s {
		m := make(map[%s]%s)
		for k, v := range pb.Get%s() {
			m[k] = %s
		}
		return m
	}()`, keyType, valueType, keyType, valueType, fieldName, valueConversion), nil
}

// generateMapToPbConversion 生成 map 到 protobuf 的转换
func (cg *CodeGenerator) generateMapToPbConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, fieldName string) (string, error) {
	mapEntry := cg.findMessage(field.GetTypeName())
	keyType, _ := cg.getGoType(mapEntry.Field[0], file)
	valueType := cg.getProtobufType(mapEntry.Field[1], file)

	// Generate value conversion logic
	valueConversion := "v"
	valueField := mapEntry.Field[1] // map value field
	if valueField.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
		valueConversion = "v.ToPB()"
	} else if valueField.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
		// For enum types, use ToPB() method
		valueConversion = "v.ToPB()"
	}

	return fmt.Sprintf(`func() map[%s]%s {
		m := make(map[%s]%s)
		for k, v := range p.%s {
			m[k] = %s
		}
		return m
	}()`, keyType, valueType, keyType, valueType, fieldName, valueConversion), nil
}

// generateRepeatedToDomainConversion 生成 repeated 到领域模型的转换
func (cg *CodeGenerator) generateRepeatedToDomainConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, fieldName string) (string, error) {
	goType, _ := cg.getGoType(field, file)

	x := xxx{cg: cg}
	conversionLogic := "s[i] = v"
	if x.Check(field, file, nil) {
		logic, err := x.ToDomainConversion(field, file, nil, "v")
		if err != nil {
			return "", err
		}
		conversionLogic = "s[i] = " + logic
	} else {
		if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
			resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
			if err != nil {
				return "", err
			}
			baseType := cg.baseTypeName(resolvedType)
			// Check if this is a cross-package reference and add package prefix for New* function
			targetFile := cg.findFileByType(field.GetTypeName())
			if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
				// Use tool-generated package for New* methods
				goImportPath := cg.opts.GetOutputPackage(targetFile)
				goAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, goImportPath), cg.opts.GetGoPackageName(targetFile))
				if goAlias != "" {
					conversionLogic = fmt.Sprintf("s[i] = *%s.New%s(v)", goAlias, baseType)
				} else {
					conversionLogic = fmt.Sprintf("s[i] = *New%s(v)", baseType)
				}
			} else {
				conversionLogic = fmt.Sprintf("s[i] = *New%s(v)", baseType)
			}
		} else if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
			resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
			if err != nil {
				return "", err
			}
			conversionLogic = fmt.Sprintf("s[i] = %s(v)", resolvedType)
		}
	}

	return fmt.Sprintf(`func() %s {
		if pb.Get%s() == nil {
			return nil
		}
		s := make(%s, len(pb.Get%s()))
		for i, v := range pb.Get%s() {
			%s
		}
		return s
	}()`, goType, fieldName, goType, fieldName, fieldName, conversionLogic), nil
}

type xx interface {
	Check(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto) bool
	ToPbConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto, refName string) (string, error)
	ToDomainConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto, refName string) (string, error)

	GetDomainType(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, parentMessage *descriptorpb.DescriptorProto) (string, error)
}

// generateInnerToDomainConversion 生成 oneof 内部字段到领域模型的转换
func (cg *CodeGenerator) generateInnerToDomainConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, sourceVar string) (string, error) {
	x := xxx{cg: cg}
	if x.Check(field, file, nil) {
		return x.ToDomainConversion(field, file, nil, sourceVar)
	}

	if field.GetTypeName() != "" {
		if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
			resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%s(%s)", resolvedType, sourceVar), nil
		}
		resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
		if err != nil {
			return "", err
		}
		baseType := cg.baseTypeName(resolvedType)
		// Check if this is a cross-package reference and add package prefix for New* function
		targetFile := cg.findFileByType(field.GetTypeName())
		if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// Use tool-generated package for New* methods
			goImportPath := cg.opts.GetOutputPackage(targetFile)
			goAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, goImportPath), cg.opts.GetGoPackageName(targetFile))
			if goAlias != "" {
				return fmt.Sprintf("%s.New%s(%s)", goAlias, baseType, sourceVar), nil
			}
		}
		return fmt.Sprintf("New%s(%s)", baseType, sourceVar), nil
	}
	return sourceVar, nil
}

// generateInnerToPbConversion 生成 oneof 内部字段到 protobuf 的转换
func (cg *CodeGenerator) generateInnerToPbConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, sourceVar string) (string, error) {
	x := xxx{cg: cg}
	if x.Check(field, file, nil) {
		return x.ToPbConversion(field, file, nil, sourceVar)
	}

	if field.GetTypeName() != "" {
		if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
			// For enum types, use ToPB() method
			return fmt.Sprintf("%s.ToPB()", sourceVar), nil
		}
		return fmt.Sprintf("%s.ToPB()", sourceVar), nil
	}
	return sourceVar, nil
}

type xxx struct {
	cg *CodeGenerator
}

func (*xxx) Check(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto) bool {
	switch field.GetType() {
	case descriptorpb.FieldDescriptorProto_TYPE_MESSAGE:

		switch field.GetTypeName() {
		case ".google.protobuf.Duration":
			return true
		case ".google.protobuf.Timestamp":
			return true
		}

		return false
	case descriptorpb.FieldDescriptorProto_TYPE_ENUM:
		switch field.GetTypeName() {
		case ".google.protobuf.FieldDescriptorProto.Type":
			return true
		}

		return false
	}

	return false
}

func (x *xxx) ToPbConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto, refName string) (string, error) {
	cg := x.cg

	switch field.GetTypeName() {
	case ".google.protobuf.Duration":
		// Check if this is a cross-package reference and add package prefix for New* function
		targetFile := cg.findFileByType(field.GetTypeName())
		if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// Use tool-generated package for New* methods
			goImportPath := cg.opts.GetOutputPackage(targetFile)
			goAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, goImportPath), cg.opts.GetGoPackageName(targetFile))
			if goAlias != "" {
				return fmt.Sprintf("%s.New(%s.Duration())", goAlias, refName), nil
			} else {
				return fmt.Sprintf("New(%s.Duration())", refName), nil
			}
		} else {
			return fmt.Sprintf("New(%s.Duration())", refName), nil
		}
	case ".google.protobuf.Timestamp":
		cg.aliasManager.AddImport(alias.ImportPbTime)
		return fmt.Sprintf("timestamppb.New(%s.Time())", refName), nil
	case ".google.protobuf.FieldDescriptorProto.Type":
		return fmt.Sprintf("%s.ToPB()", refName), nil
	}

	return "", errors.ErrUnsupported
}

func (x *xxx) ToDomainConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, message *descriptorpb.DescriptorProto, refName string) (string, error) {
	// cg := x.cg

	switch field.GetTypeName() {
	case ".google.protobuf.Duration":
		return fmt.Sprintf("time.Duration(%s)", refName), nil
	case ".google.protobuf.Timestamp":
		return fmt.Sprintf("time.Time(%s.AsTime().Local())", refName), nil
	case ".google.protobuf.FieldDescriptorProto.Type":
		return fmt.Sprintf("int64(%s)", refName), nil
	}

	return "", errors.ErrUnsupported
}

func (x *xxx) GetDomainType(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, parentMessage *descriptorpb.DescriptorProto) (string, error) {
	cg := x.cg
	var baseType string
	var isPointer bool

	switch field.GetTypeName() {
	case ".google.protobuf.Timestamp":
		cg.aliasManager.AddImport(alias.ImportTime)
		baseType = "time.Time"
		isPointer = false
	case ".google.protobuf.Duration":
		cg.aliasManager.AddImport(alias.ImportTime)
		baseType = "time.Duration"
		isPointer = false
	case ".google.protobuf.FieldDescriptorProto.Type":
		return "int64", nil
	default:
		resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
		if err != nil {
			return "", err
		}
		baseType = resolvedType
		isPointer = field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	}

	if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return "[]" + baseType, nil
	}

	if isPointer {
		return "*" + baseType, nil
	}

	return baseType, nil
}

// generateRepeatedToPbConversion 生成 repeated 到 protobuf 的转换
func (cg *CodeGenerator) generateRepeatedToPbConversion(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, fieldName string) (string, error) {
	pbType := cg.getProtobufType(field, file)

	x := xxx{cg: cg}
	conversionLogic := "s[i] = v"
	if x.Check(field, file, nil) {
		logic, err := x.ToPbConversion(field, file, nil, "v")
		if err != nil {
			return "", err
		}
		conversionLogic = "s[i] = " + logic
	} else {
		if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
			switch field.GetTypeName() {
			case ".google.protobuf.Duration":
				conversionLogic = "s[i] = time.Duration(v)"
			default:
				conversionLogic = "s[i] = v.ToPB()"
			}
		} else if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
			// For enum types in repeated fields, use ToPB() method
			conversionLogic = "s[i] = v.ToPB()"
		}
	}

	return fmt.Sprintf(`func() %s {
		if p.%s == nil {
			return nil
		}
		s := make(%s, len(p.%s))
		for i, v := range p.%s {
			%s
		}
		return s
	}()`, pbType, fieldName, pbType, fieldName, fieldName, conversionLogic), nil
}

// baseTypeName 获取基本类型名称
func (cg *CodeGenerator) baseTypeName(typeName string) string {
	parts := strings.Split(typeName, ".")

	// 移除空的第一个部分（如果类型名以.开头）
	if len(parts) > 0 && parts[0] == "" {
		parts = parts[1:]
	}

	// 如果只有一个部分，直接返回
	if len(parts) <= 1 {
		if len(parts) == 1 {
			return parts[0]
		}
		return ""
	}

	// 返回最后一个部分（简化的类型名称）
	// 例如：.example.Project.ProjectMetadata -> ProjectMetadata
	return parts[len(parts)-1]
}

// getProtobufTypeName 获取protobuf的完整类型名称（用于protobuf转换）
func (cg *CodeGenerator) getProtobufTypeName(typeName string) string {
	parts := strings.Split(typeName, ".")

	// 移除空的第一个部分（如果类型名以.开头）
	if len(parts) > 0 && parts[0] == "" {
		parts = parts[1:]
	}

	// 如果只有一个部分，直接返回
	if len(parts) <= 1 {
		if len(parts) == 1 {
			return parts[0]
		}
		return ""
	}

	// 查找包名和消息层次结构的分界点
	// 包名通常是小写，消息名通常以大写字母开头
	var messageStartIndex int
	for i, part := range parts {
		if len(part) > 0 && part[0] >= 'A' && part[0] <= 'Z' {
			messageStartIndex = i
			break
		}
	}

	// 如果找到了消息开始位置，将消息层次结构用下划线连接
	if messageStartIndex < len(parts) {
		messageParts := parts[messageStartIndex:]
		return strings.Join(messageParts, "_")
	}

	// 如果没有找到消息开始位置，返回最后一个部分
	return parts[len(parts)-1]
}

// toCamelCase 将 snake_case 转换为 CamelCase
var commonInitialisms = map[string]bool{
	"API":   true,
	"ASCII": true,
	"CPU":   true,
	"CSS":   true,
	"DNS":   true,
	"EOF":   true,
	"GUID":  true,
	"HTML":  true,
	"HTTP":  true,
	"HTTPS": true,
	"ID":    true,
	"IP":    true,
	"JSON":  true,
	"LHS":   true,
	"QPS":   true,
	"RAM":   true,
	"RHS":   true,
	"RPC":   true,
	"SLA":   true,
	"SMTP":  true,
	"SQL":   true,
	"SSH":   true,
	"TCP":   true,
	"TLS":   true,
	"TTL":   true,
	"UDP":   true,
	"UI":    true,
	"UID":   true,
	"UUID":  true,
	"URI":   true,
	"URL":   true,
	"UTF8":  true,
	"VM":    true,
	"XML":   true,
	"XMPP":  true,
	"XSRF":  true,
	"XSS":   true,
}

func (cg *CodeGenerator) toCamelCase(s string) string {
	if s == "" {
		return ""
	}

	parts := strings.Split(s, "_")
	var result strings.Builder
	for _, part := range parts {
		if len(part) > 0 {
			upperPart := strings.ToUpper(part)
			if commonInitialisms[upperPart] && false {
				result.WriteString(upperPart)
			} else {
				result.WriteString(strings.ToUpper(part[:1]) + part[1:])
			}
		}
	}
	return result.String()
}

func (cg *CodeGenerator) getGoType(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto) (string, error) {
	if cg.isMapField(field) {
		mapEntry := cg.findMessage(field.GetTypeName())
		keyType, err := cg.getGoType(mapEntry.Field[0], file)
		if err != nil {
			return "", err
		}
		valueType, err := cg.getGoType(mapEntry.Field[1], file)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("map[%s]%s", keyType, valueType), nil
	}

	return cg.getGoTypeWithMessage(field, file, nil)
}

// getGoTypeWithMessage 获取Go类型（带父消息上下文）
func (cg *CodeGenerator) getGoTypeWithMessage(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto, parentMessage *descriptorpb.DescriptorProto) (string, error) {
	// 如果有父消息，使用新的map字段检测方法
	if parentMessage != nil && cg.isMapFieldInMessage(field, parentMessage) {
		// 从父消息的嵌套类型中查找map entry
		typeName := field.GetTypeName()
		parts := strings.Split(typeName, ".")
		entryTypeName := parts[len(parts)-1]

		var mapEntry *descriptorpb.DescriptorProto
		for _, nested := range parentMessage.NestedType {
			if nested.GetName() == entryTypeName {
				mapEntry = nested
				break
			}
		}

		if mapEntry != nil {
			keyType, err := cg.getGoType(mapEntry.Field[0], file)
			if err != nil {
				return "", err
			}
			valueType, err := cg.getGoType(mapEntry.Field[1], file)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("map[%s]%s", keyType, valueType), nil
		}
	}

	// 回退到原有的map字段检测方法
	if cg.isMapField(field) {
		mapEntry := cg.findMessage(field.GetTypeName())
		if mapEntry != nil {
			keyType, err := cg.getGoType(mapEntry.Field[0], file)
			if err != nil {
				return "", err
			}
			valueType, err := cg.getGoType(mapEntry.Field[1], file)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("map[%s]%s", keyType, valueType), nil
		}
	}

	var baseType string
	var isPointer bool

	x := xxx{cg: cg}
	if x.Check(field, file, parentMessage) {
		return x.GetDomainType(field, file, parentMessage)
	}

	if field.GetTypeName() != "" {
		resolvedType, err := cg.resolveCrossPackageType(field.GetTypeName(), file)
		if err != nil {
			return "", err
		}
		baseType = resolvedType
		isPointer = field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	} else {
		switch field.GetType() {
		case descriptorpb.FieldDescriptorProto_TYPE_DOUBLE:
			baseType = "float64"
		case descriptorpb.FieldDescriptorProto_TYPE_FLOAT:
			baseType = "float32"
		case descriptorpb.FieldDescriptorProto_TYPE_INT64:
			baseType = "int64"
		case descriptorpb.FieldDescriptorProto_TYPE_UINT64:
			baseType = "uint64"
		case descriptorpb.FieldDescriptorProto_TYPE_INT32:
			baseType = "int32"
		case descriptorpb.FieldDescriptorProto_TYPE_FIXED64:
			baseType = "uint64"
		case descriptorpb.FieldDescriptorProto_TYPE_FIXED32:
			baseType = "uint32"
		case descriptorpb.FieldDescriptorProto_TYPE_BOOL:
			baseType = "bool"
		case descriptorpb.FieldDescriptorProto_TYPE_STRING:
			baseType = "string"
		case descriptorpb.FieldDescriptorProto_TYPE_BYTES:
			baseType = "[]byte"
		case descriptorpb.FieldDescriptorProto_TYPE_UINT32:
			baseType = "uint32"
		case descriptorpb.FieldDescriptorProto_TYPE_SFIXED32:
			baseType = "int32"
		case descriptorpb.FieldDescriptorProto_TYPE_SFIXED64:
			baseType = "int64"
		case descriptorpb.FieldDescriptorProto_TYPE_SINT32:
			baseType = "int32"
		case descriptorpb.FieldDescriptorProto_TYPE_SINT64:
			baseType = "int64"
		default:
			return "", fmt.Errorf("unsupported field type: %v", field.GetType())
		}

		if field.OneofIndex != nil && !cg.fieldIsRealOneof(parentMessage, field) {
			isPointer = true
		}
	}

	switch file.GetSyntax() {
	case "", "proto2":
		if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL {
			isPointer = true
		}
	}

	if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return "[]" + baseType, nil
	}

	if isPointer {
		return "*" + baseType, nil
	}

	return baseType, nil

	xx := "nil" + file.GetSyntax() + "|"
	if field.OneofIndex != nil {
		xx = "ONEOFINDEX(" + strconv.Itoa(int(*field.OneofIndex)) + ")"
	}
	return baseType + "/*" + xx + "_" + field.GetTypeName() + "*/", nil
}

func (cg *CodeGenerator) getProtobufType(field *descriptorpb.FieldDescriptorProto, file *descriptorpb.FileDescriptorProto) string {
	var baseType string
	switch field.GetType() {
	case descriptorpb.FieldDescriptorProto_TYPE_DOUBLE:
		baseType = "float64"
	case descriptorpb.FieldDescriptorProto_TYPE_FLOAT:
		baseType = "float32"
	case descriptorpb.FieldDescriptorProto_TYPE_INT64:
		baseType = "int64"
	case descriptorpb.FieldDescriptorProto_TYPE_UINT64:
		baseType = "uint64"
	case descriptorpb.FieldDescriptorProto_TYPE_INT32:
		baseType = "int32"
	case descriptorpb.FieldDescriptorProto_TYPE_FIXED64:
		baseType = "uint64"
	case descriptorpb.FieldDescriptorProto_TYPE_FIXED32:
		baseType = "uint32"
	case descriptorpb.FieldDescriptorProto_TYPE_BOOL:
		baseType = "bool"
	case descriptorpb.FieldDescriptorProto_TYPE_STRING:
		baseType = "string"
	case descriptorpb.FieldDescriptorProto_TYPE_BYTES:
		baseType = "[]byte"
	case descriptorpb.FieldDescriptorProto_TYPE_UINT32:
		baseType = "uint32"
	case descriptorpb.FieldDescriptorProto_TYPE_SFIXED32:
		baseType = "int32"
	case descriptorpb.FieldDescriptorProto_TYPE_SFIXED64:
		baseType = "int64"
	case descriptorpb.FieldDescriptorProto_TYPE_SINT32:
		baseType = "int32"
	case descriptorpb.FieldDescriptorProto_TYPE_SINT64:
		baseType = "int64"
	case descriptorpb.FieldDescriptorProto_TYPE_MESSAGE:
		// 检查是否为跨包类型
		targetFile := cg.findFileByType(field.GetTypeName())
		if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// 跨包类型，使用protobuf包别名
			pbImportPath := cg.opts.GetProtobufImportPath(targetFile)
			pbImportPath = strings.Trim(pbImportPath, `"`)
			pbAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, pbImportPath), cg.extractPackageNameFromPath(pbImportPath, false))
			if pbAlias != "" {
				baseType = "*" + pbAlias + "." + cg.getProtobufTypeName(field.GetTypeName())
			} else {
				baseType = "*" + cg.getProtobufTypeName(field.GetTypeName())
			}
		} else {
			// 同包类型，使用gen包别名
			pbImportPath := cg.opts.GetProtobufImportPath(file)
			pbImportPath = strings.Trim(pbImportPath, `"`)
			pbAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, pbImportPath), cg.extractPackageNameFromPath(pbImportPath, false))
			if pbAlias != "" {
				baseType = "*" + pbAlias + "." + cg.getProtobufTypeName(field.GetTypeName())
			} else {
				baseType = "*" + cg.getProtobufTypeName(field.GetTypeName())
			}
		}
	case descriptorpb.FieldDescriptorProto_TYPE_ENUM:
		// 检查是否为跨包类型
		targetFile := cg.findFileByType(field.GetTypeName())
		if targetFile != nil && cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(file) {
			// 跨包类型，使用protobuf包别名
			pbImportPath := cg.opts.GetProtobufImportPath(targetFile)
			pbImportPath = strings.Trim(pbImportPath, `"`)
			pbAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, pbImportPath), cg.extractPackageNameFromPath(pbImportPath, false))
			if pbAlias != "" {
				baseType = pbAlias + "." + cg.getProtobufTypeName(field.GetTypeName())
			} else {
				baseType = cg.getProtobufTypeName(field.GetTypeName())
			}
		} else {
			// 同包类型，使用gen包别名
			pbImportPath := cg.opts.GetProtobufImportPath(file)
			pbImportPath = strings.Trim(pbImportPath, `"`)
			pbAlias := cg.aliasManager.AddCustomImport(fmt.Sprintf(`"%s"`, pbImportPath), cg.extractPackageNameFromPath(pbImportPath, false))
			if pbAlias != "" {
				baseType = pbAlias + "." + cg.getProtobufTypeName(field.GetTypeName())
			} else {
				baseType = cg.getProtobufTypeName(field.GetTypeName())
			}
		}
	default:
		return ""
	}

	if field.GetLabel() == descriptorpb.FieldDescriptorProto_LABEL_REPEATED {
		return "[]" + baseType
	}

	// For non-repeated enum fields, no pointer prefix
	if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
		return baseType
	}

	return baseType
}

func (cg *CodeGenerator) getFieldTag(field *descriptorpb.FieldDescriptorProto, rule *validate.FieldRules) string {
	tag := fmt.Sprintf(`json:"%s"`, field.GetName())
	if cg.opts.OmitEmpty {
		tag = fmt.Sprintf(`json:"%s,omitempty"`, field.GetName())
	}

	if rule != nil {
		if rule.GetRequired() {
			tag += ` validate:"required"`
		}

		for _, cel := range rule.GetCel() {
			tag += ` cel:"` + cel.GetId() + `"`
		}
	}

	return fmt.Sprintf("`%s`", tag)
}

// resolveCrossPackageType 解析跨包类型
func (cg *CodeGenerator) resolveCrossPackageType(typeName string, currentFile *descriptorpb.FileDescriptorProto) (string, error) {
	// 查找类型所在的文件
	targetFile := cg.findFileByType(typeName)
	if targetFile == nil {
		// 如果找不到文件，返回类型名的最后一部分。这可能是一个已知类型或一个错误。
		return cg.baseTypeName(typeName), nil
	}

	// 检查目标文件和当前文件是否在同一个 Go 包中
	if cg.opts.GetGoPackageName(targetFile) != cg.opts.GetGoPackageName(currentFile) {
		// 跨 Go 包，需要使用工具生成包的别名（用于结构体类型定义）
		goImportPath := cg.opts.GetOutputPackage(targetFile)
		// 使用包名作为首选别名，确保一致性
		goPackageName := cg.opts.GetGoPackageName(targetFile)
		alias := cg.aliasManager.AddCustomImport(goImportPath, goPackageName)
		if alias != "" {
			return fmt.Sprintf("%s.%s", alias, cg.baseTypeName(typeName)), nil
		}
		// 如果找不到别名，可能是一个问题，但作为后备返回基本名称
	}

	// 同包情况下，对于嵌套类型，我们使用简化的类型名称
	// 因为我们生成的是简化的类型名称（如 ProjectMetadata），而不是完整的层次结构名称（如 Project_ProjectMetadata）
	return cg.baseTypeName(typeName), nil
}
