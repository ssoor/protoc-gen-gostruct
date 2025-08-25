package config

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ssoor/protoc-gen-gostruct/internal/constants"
	"google.golang.org/protobuf/types/descriptorpb"
)

// 默认配置值
const (
	DefaultOmitEmpty       = false
	DefaultGenerateConvert = false
	DefaultGenerateStruct  = true
	DefaultSourceRelative  = false
)

// Config 配置类型别名，保持向后兼容
type Config = Options

// Options 生成选项配置
type Options struct {
	// 基础配置
	OmitEmpty       bool   // 是否在json tag中包含omitempty
	GenerateStruct  bool   // 是否生成结构体定义
	GenerateConvert bool   // 是否生成转换方法
	PbPackage       string // protoc生成的包路径，默认为当前包
	OutputDir       string // 输出目录，默认为types
	OutputPackage   string // 输出包路径，默认为 protoc 包路径
	SourceRelative  bool   // 是否使用source_relative路径

	// 自定义导入路径
	TimeImportPath string

	// 转换方法相关配置
	PbPackageAlias string // protoc生成包的别名，默认为"gen"

	// 预计算的字段，避免重复计算
	PbPackagePath    string // 实际使用的pb包路径（从PbPackage或fileDesc.Options.GoPackage获取）
	PbPackageName    string // pb包名（从PbPackagePath提取的最后一部分）
	ProtocTypePrefix string // protoc类型前缀（如果有包名则为"pkgName."，否则为空）
}

// NewOptions 创建默认配置选项
func NewOptions() *Options {
	return &Options{
		OmitEmpty:       DefaultOmitEmpty,
		GenerateStruct:  DefaultGenerateStruct,
		GenerateConvert: DefaultGenerateConvert,
		PbPackage:       "",
		OutputDir:       constants.DefaultOutputDir,
		OutputPackage:   constants.DefaultOutputPackage,
		TimeImportPath:  constants.DefaultTimeImportPath,
		SourceRelative:  DefaultSourceRelative,
		PbPackageAlias:  "", // 不设置默认值，让别名管理器根据proto配置或包名自动生成
	}
}

// ParseFromParameter 从参数字符串解析配置
func ParseFromParameter(parameter string) (*Options, error) {
	opts := NewOptions()
	if err := opts.ParseFromParameter(parameter); err != nil {
		return nil, err
	}
	return opts, nil
}

// ParseFromParameter 从参数字符串解析配置
func (o *Options) ParseFromParameter(parameter string) error {
	if parameter == "" {
		return nil
	}

	// 解析参数，格式如: omitempty=true,convert=false,pb_package=pb
	params := strings.Split(parameter, ",")
	for _, param := range params {
		param = strings.TrimSpace(param)
		if param == "" {
			continue
		}

		parts := strings.SplitN(param, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		if err := o.setOption(key, value); err != nil {
			return fmt.Errorf("invalid option %s=%s: %w", key, value, err)
		}
	}

	return nil
}

// setOption 设置单个配置选项
func (o *Options) setOption(key, value string) error {
	switch key {
	case constants.KeyOmitEmpty:
		o.OmitEmpty = value == "true"
	case constants.KeyStruct:
		o.GenerateStruct = value == "true"
	case constants.KeyConvert:
		o.GenerateConvert = value == "true"
	case constants.KeyPbPackage:
		o.PbPackage = value
	case constants.KeyPbPackageAlias:
		o.PbPackageAlias = value
	case constants.KeyOutputDir:
		o.OutputDir = value
	case constants.KeyOutputPackage:
		o.OutputPackage = value
	case constants.KeySourceRelative, constants.KeyPaths:
		// 支持 paths=source_relative 参数
		if key == constants.KeyPaths {
			o.SourceRelative = value == "source_relative"
		} else {
			o.SourceRelative = value == "true"
		}
	case constants.KeyTimeImportPath:
		o.TimeImportPath = value
	default:
		// 忽略未知选项，保持兼容性
		return nil
	}
	return nil
}

// PreparePackageInfo 预计算pb包相关信息
func (o *Options) PreparePackageInfo(fileDesc *descriptorpb.FileDescriptorProto) {
	// 获取pb包路径
	pbPackagePath := o.PbPackage
	if pbPackagePath == "" && fileDesc.Options != nil && fileDesc.Options.GoPackage != nil {
		goPackage := fileDesc.GetOptions().GetGoPackage()
		// 如果go_package包含分号，取分号前的部分作为导入路径
		if idx := strings.Index(goPackage, ";"); idx != -1 {
			pbPackagePath = goPackage[:idx]
		} else {
			pbPackagePath = goPackage
		}
	}

	o.PbPackagePath = pbPackagePath

	// 提取包名
	if pbPackagePath != "" {
		parts := strings.Split(pbPackagePath, "/")
		pkgName := parts[len(parts)-1]
		// 处理包名中可能包含的版本号或其他后缀
		if idx := strings.Index(pkgName, ";"); idx != -1 {
			pkgName = pkgName[idx+1:]
		}
		o.PbPackageName = pkgName
		o.ProtocTypePrefix = o.PbPackageName + "."
	} else {
		o.PbPackageName = ""
		o.ProtocTypePrefix = ""
	}
}

// GetOutputFileName 获取输出文件名
func (o *Options) GetOutputFileName(protoFilename string) string {
	if o.SourceRelative {
		// 使用source_relative路径
		dir := ""
		if idx := strings.LastIndex(protoFilename, "/"); idx != -1 {
			dir = protoFilename[:idx+1]
		}
		baseName := strings.TrimSuffix(protoFilename[len(dir):], ".proto")
		// 修正路径生成逻辑：应该是 types/subdir/ 而不是 subdir/types/
		if dir != "" {
			return dir + baseName + ".pb.gostruct.go"
		} else {
			return baseName + ".pb.gostruct.go"
		}
	}

	// 默认路径
	baseName := strings.TrimSuffix(protoFilename, ".proto")
	return baseName + ".pb.gostruct.go"
}

// GetGoPackageName 获取Go包名
func (o *Options) GetGoPackageName(file *descriptorpb.FileDescriptorProto) string {
	if goPackage := file.GetOptions().GetGoPackage(); goPackage != "" {
		if idx := strings.LastIndex(goPackage, "/"); idx != -1 {
			return goPackage[idx+1:]
		}
		return goPackage
	}

	if pkg := file.GetPackage(); pkg != "" {
		return strings.ReplaceAll(pkg, ".", "_")
	}

	baseName := strings.TrimSuffix(file.GetName(), ".proto")
	if idx := strings.LastIndex(baseName, "/"); idx != -1 {
		baseName = baseName[idx+1:]
	}
	return strings.ReplaceAll(baseName, "-", "_")
}

// Validate 验证配置的有效性
func (o *Options) Validate() error {
	if o.OutputDir == "" {
		return fmt.Errorf("output directory cannot be empty")
	}
	return nil
}

// GetProtocTypeName 获取protoc生成的类型名（不包含包前缀）
func (o *Options) GetProtocTypeName(message *descriptorpb.DescriptorProto, file *descriptorpb.FileDescriptorProto) string {
	// 构建消息的完整路径
	messagePath := o.findMessagePath(message, file)
	parts := strings.Split(messagePath, ".")

	// 构建类型名
	var typeName string
	if len(parts) > 1 {
		// 嵌套类型：用下划线连接所有部分
		var nameparts []string
		for _, part := range parts {
			nameparts = append(nameparts, o.toCamelCase(part))
		}
		typeName = strings.Join(nameparts, "_")
	} else {
		// 非嵌套类型
		typeName = o.toCamelCase(message.GetName())
	}

	// 只返回类型名，不包含包前缀（包前缀在使用时添加）
	return typeName
}

// GetProtobufImportPath 获取protobuf导入路径
func (o *Options) GetProtobufImportPath(file *descriptorpb.FileDescriptorProto) string {
	// 优先使用配置的PbPackage
	if o.PbPackage != "" {
		return fmt.Sprintf("\"%s\"", o.PbPackage)
	}

	// 如果没有配置PbPackage，尝试从文件的go_package选项获取
	if file != nil && file.Options != nil && file.Options.GoPackage != nil {
		goPackage := file.GetOptions().GetGoPackage()
		if goPackage != "" {
			// 如果go_package包含分号，取分号前的部分作为导入路径
			if idx := strings.Index(goPackage, ";"); idx != -1 {
				return fmt.Sprintf("\"%s\"", goPackage[:idx])
			} else {
				return fmt.Sprintf("\"%s\"", goPackage)
			}
		}
	}

	return ""
}

// findMessagePath 查找消息在文件中的路径
func (o *Options) findMessagePath(target *descriptorpb.DescriptorProto, fileDesc *descriptorpb.FileDescriptorProto) string {
	// 在顶级消息中查找
	for _, msg := range fileDesc.MessageType {
		if path := o.findMessagePathInMessage(target, msg, msg.GetName()); path != "" {
			return path
		}
	}
	return target.GetName()
}

// findMessagePathInMessage 在消息中递归查找目标消息的路径
func (o *Options) findMessagePathInMessage(target *descriptorpb.DescriptorProto, current *descriptorpb.DescriptorProto, currentPath string) string {
	if target == current {
		return currentPath
	}

	// 在嵌套消息中查找
	for _, nested := range current.NestedType {
		// 跳过map entry类型
		if !o.isMapEntryType(nested) {
			nestedPath := currentPath + "." + nested.GetName()
			if path := o.findMessagePathInMessage(target, nested, nestedPath); path != "" {
				return path
			}
		}
	}
	return ""
}

// isMapEntryType 检查消息是否为map entry类型
func (o *Options) isMapEntryType(message *descriptorpb.DescriptorProto) bool {
	// 检查是否有map_entry选项
	if message.Options != nil && message.Options.MapEntry != nil && message.GetOptions().GetMapEntry() {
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

// toCamelCase 将snake_case转换为CamelCase
func (o *Options) toCamelCase(s string) string {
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

// GetOutputPackage 获取文件的输出包路径，用于跨包导入
func (o *Options) GetOutputPackage(file *descriptorpb.FileDescriptorProto) string {
	if file == nil {
		return ""
	}
	goImportPath := filepath.Dir(filepath.Join(o.OutputPackage, o.GetOutputFileName(file.GetName())))
	// 跳过 google.protobuf 内置类型，这些类型不需要生成导入
	if !strings.HasSuffix(goImportPath, "google/protobuf") {
		return goImportPath
	}

	// 首先尝试从go_package选项获取导入路径
	if file.Options != nil && file.Options.GoPackage != nil {
		goPackage := file.GetOptions().GetGoPackage()
		if goPackage != "" {
			// 如果go_package包含分号，取分号前的部分作为导入路径
			if idx := strings.Index(goPackage, ";"); idx != -1 {
				return goPackage[:idx]
			} else {
				return goPackage
			}
		}
	}

	// 如果没有go_package选项，使用基于proto文件路径的默认逻辑
	protoPath := file.GetName()
	if strings.Contains(protoPath, "/") {
		dir := protoPath[:strings.LastIndex(protoPath, "/")]
		// 对于项目内的文件，生成完整的包路径
		return filepath.Join(o.OutputPackage, dir)
	}

	// 同级目录
	return o.OutputPackage
}
