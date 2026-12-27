// Declarations of github.com/RichardKnop/machinery/v1 at v1.10.8 (declaration-only, no body; the
// task registration and sending surface only).

package machinery

import (
	"context"

	"github.com/RichardKnop/machinery/v1/tasks"
)

type AsyncResult struct{}

type Server struct{}

func (server *Server) RegisterTasks(namedTaskFuncs map[string]interface{}) error
func (server *Server) RegisterTask(name string, taskFunc interface{}) error
func (server *Server) IsTaskRegistered(name string) bool
func (server *Server) SendTaskWithContext(ctx context.Context, signature *tasks.Signature) (*AsyncResult, error)
func (server *Server) SendTask(signature *tasks.Signature) (*AsyncResult, error)

type Worker struct{}

func (server *Server) NewWorker(consumerTag string, concurrency int) *Worker
func (worker *Worker) Launch() error
