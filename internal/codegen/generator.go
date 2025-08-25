package codegen

import (
	"fmt"
	"go/format"
	"os"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/ssoor/protoc-gen-gostruct/internal/config"
)

// Generator 主代码生成器，负责协调各个组件
type Generator struct {
	config *config.Options
}

// NewGenerator 创建新的代码生成器
func NewGenerator(cfg *config.Options) *Generator {
	return &Generator{
		config: cfg,
	}
}

// Generate 生成代码
func (g *Generator) Generate(req *pluginpb.CodeGeneratorRequest) (*pluginpb.CodeGeneratorResponse, error) {
	resp := &pluginpb.CodeGeneratorResponse{}
	resp.SupportedFeatures = proto.Uint64(uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL))

	// 创建代码生成器并设置所有文件（用于跨包类型查找）
	codeGen := NewCodeGenerator(g.config)
	codeGen.SetAllFiles(req.ProtoFile)

	// 处理每个要生成的文件
	for _, fileName := range req.FileToGenerate {
		file := g.findFileByName(req.ProtoFile, fileName)
		if file == nil {
			continue
		}

		// 生成文件内容
		content, err := codeGen.GenerateFile(file)
		if err != nil {
			return nil, fmt.Errorf("failed to generate file %s: %w", fileName, err)
		}

		formatted, err := format.Source([]byte(content))
		if err != nil {
			fn := "/mnt/source_code/dev/protoc-gen-gostruct/test.log"
			dy, err := os.ReadFile(fn)
			if err != nil {
				panic("!!!")
			}
			da := fmt.Sprintf("(%s)\n", string(content))
			os.WriteFile(fn, append(dy, []byte(da)...), 0644)

			return nil, fmt.Errorf("failed to format file %s: %w", fileName, err)
		}
		content = string(formatted)

		// 计算输出文件名
		outputFileName := g.config.GetOutputFileName(fileName)

		// 添加到响应
		resp.File = append(resp.File, &pluginpb.CodeGeneratorResponse_File{
			Name:    &outputFileName,
			Content: &content,
		})
	}

	return resp, nil
}

// findFileByName 根据文件名查找文件描述符
func (g *Generator) findFileByName(files []*descriptorpb.FileDescriptorProto, name string) *descriptorpb.FileDescriptorProto {
	for _, file := range files {
		if file.GetName() == name {
			return file
		}
	}
	return nil
}
