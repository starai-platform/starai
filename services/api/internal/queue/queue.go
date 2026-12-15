package queue

import (
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"
)

const (
	TypeImageTask         = "image:generate"
	TypeComposeTask       = "media:compose"
	TypeWorkflowTask      = "workflow:run"
	QueueDefault          = "default"
	QueueImage            = "image"
	QueueImagePriority    = "image_priority"
	QueueWorkflow         = "workflow"
	QueueWorkflowPriority = "workflow_priority"
)

type ImageTaskPayload struct {
	TaskNo    string                 `json:"task_no"`
	UserID    int64                  `json:"user_id"`
	ModelID   int64                  `json:"model_id"`
	ModelCode string                 `json:"model_code"`
	Input     map[string]interface{} `json:"input"`
}

type WorkflowTaskPayload struct {
	ProjectID int64 `json:"project_id"`
	UserID    int64 `json:"user_id"`
}

type ComposeTaskPayload struct {
	TaskNo string                 `json:"task_no"`
	UserID int64                  `json:"user_id"`
	Input  map[string]interface{} `json:"input"`
}

func NewClient(redisURL string) (*asynq.Client, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, err
	}
	return asynq.NewClient(opt), nil
}

func ImageQueueForPriority(priority string) string {
	if priority == "high" {
		return QueueImagePriority
	}
	return QueueImage
}

func WorkflowQueueForPriority(priority string) string {
	if priority == "high" {
		return QueueWorkflowPriority
	}
	return QueueWorkflow
}

func EnqueueImageTask(client *asynq.Client, payload ImageTaskPayload) error {
	return EnqueueImageTaskWithPriority(client, payload, "normal")
}

func EnqueueImageTaskWithPriority(client *asynq.Client, payload ImageTaskPayload, priority string) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	task := asynq.NewTask(TypeImageTask, data)
	// 视频异步轮询默认 15 分钟，但模型可通过 poll_timeout_sec 覆盖，
	// 需高于 asynq 默认 30 分钟任务超时以兼容长轮询配置。
	_, err = client.Enqueue(task, asynq.Queue(ImageQueueForPriority(priority)), asynq.MaxRetry(3), asynq.Timeout(90*time.Minute))
	return err
}

func EnqueueWorkflowTask(client *asynq.Client, payload WorkflowTaskPayload) error {
	return EnqueueWorkflowTaskWithPriority(client, payload, "normal")
}

func EnqueueWorkflowTaskWithPriority(client *asynq.Client, payload WorkflowTaskPayload, priority string) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	task := asynq.NewTask(TypeWorkflowTask, data)
	// AI 漫剧会串行经历规划、关键帧、视频片段和合成，默认 30 分钟不足以
	// 覆盖正常的第三方视频轮询。阶段状态由数据库持久化，超时仍保留兜底重试。
	_, err = client.Enqueue(task, asynq.Queue(WorkflowQueueForPriority(priority)), asynq.MaxRetry(1), asynq.Timeout(6*time.Hour))
	return err
}

func EnqueueComposeTask(client *asynq.Client, payload ComposeTaskPayload) error {
	return EnqueueComposeTaskWithPriority(client, payload, "normal")
}

func EnqueueComposeTaskWithPriority(client *asynq.Client, payload ComposeTaskPayload, priority string) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	task := asynq.NewTask(TypeComposeTask, data)
	_, err = client.Enqueue(task, asynq.Queue(ImageQueueForPriority(priority)), asynq.MaxRetry(1), asynq.Timeout(90*time.Minute))
	return err
}
