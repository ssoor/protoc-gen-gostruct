package errors

import (
	"fmt"
)

// ErrorType 错误类型
type ErrorType int

const (
	// ErrTypeConfig 配置错误
	ErrTypeConfig ErrorType = iota
	// ErrTypeGeneration 代码生成错误
	ErrTypeGeneration
	// ErrTypeValidation 验证错误
	ErrTypeValidation
	// ErrTypeIO 输入输出错误
	ErrTypeIO
)

// Error 自定义错误类型
type Error struct {
	Type    ErrorType
	Message string
	Cause   error
	Context map[string]interface{}
}

// Error 实现error接口
func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	return e.Message
}

// Unwrap 实现errors.Unwrap接口
func (e *Error) Unwrap() error {
	return e.Cause
}

// WithContext 添加上下文信息
func (e *Error) WithContext(key string, value interface{}) *Error {
	if e.Context == nil {
		e.Context = make(map[string]interface{})
	}
	e.Context[key] = value
	return e
}

// NewError 创建新的错误
func NewError(errType ErrorType, message string) *Error {
	return &Error{
		Type:    errType,
		Message: message,
	}
}

// WrapError 包装现有错误
func WrapError(errType ErrorType, message string, cause error) *Error {
	return &Error{
		Type:    errType,
		Message: message,
		Cause:   cause,
	}
}

// 预定义的错误创建函数

// NewConfigError 创建配置错误
func NewConfigError(message string, args ...interface{}) *Error {
	return NewError(ErrTypeConfig, fmt.Sprintf(message, args...))
}

// NewGenerationError 创建代码生成错误
func NewGenerationError(message string, args ...interface{}) *Error {
	return NewError(ErrTypeGeneration, fmt.Sprintf(message, args...))
}

// NewValidationError 创建验证错误
func NewValidationError(message string, args ...interface{}) *Error {
	return NewError(ErrTypeValidation, fmt.Sprintf(message, args...))
}

// NewIOError 创建IO错误
func NewIOError(message string, args ...interface{}) *Error {
	return NewError(ErrTypeIO, fmt.Sprintf(message, args...))
}

// WrapConfigError 包装配置错误
func WrapConfigError(message string, cause error) *Error {
	return WrapError(ErrTypeConfig, message, cause)
}

// WrapGenerationError 包装代码生成错误
func WrapGenerationError(message string, cause error) *Error {
	return WrapError(ErrTypeGeneration, message, cause)
}

// WrapValidationError 包装验证错误
func WrapValidationError(message string, cause error) *Error {
	return WrapError(ErrTypeValidation, message, cause)
}

// WrapIOError 包装IO错误
func WrapIOError(message string, cause error) *Error {
	return WrapError(ErrTypeIO, message, cause)
}

// IsType 检查错误类型
func IsType(err error, errType ErrorType) bool {
	if customErr, ok := err.(*Error); ok {
		return customErr.Type == errType
	}
	return false
}

// GetContext 获取错误上下文
func GetContext(err error) map[string]interface{} {
	if customErr, ok := err.(*Error); ok {
		return customErr.Context
	}
	return nil
}