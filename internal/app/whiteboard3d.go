package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/OUBIGFA/FreeFolio/internal/agent"
	"github.com/OUBIGFA/FreeFolio/internal/editor"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"github.com/OUBIGFA/FreeFolio/internal/i18n"
	"github.com/OUBIGFA/FreeFolio/internal/localresource"
	"github.com/OUBIGFA/FreeFolio/internal/model3d"
	"github.com/OUBIGFA/FreeFolio/internal/whiteboard"
	"github.com/egoist/mygo"
)

// Export copies original model bytes and any bundled material archive unchanged.
func (wa *whiteboardAIFeature) save3DAsset(rel string, read func(string) ([]byte, error)) {
	parent := wa.host.window()
	wa.host.backgroundResult(func() func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: i18n.T("导出 3D 文件"), DefaultPath: path.Base(unescapeImagePath(rel))})
		if err == nil && dest != "" {
			var data []byte
			data, err = read(rel)
			if err == nil {
				err = fsutil.WriteFileAtomic(dest, data, 0644)
			}
		}
		return func() {
			if err != nil {
				wa.host.notify("另存为失败；%v", err)
			}
		}
	})
}

func (wa *whiteboardAIFeature) generate3D(ctx context.Context, d *document, job editor.BoardAIJob, progress func(string), settings func(whiteboard.AINode) (agent.Settings, error), mgr *localresource.ComfyManager, cfg localresource.ComfyConfig) ([]editor.BoardAIMedia, error) {
	var files []agent.ThreeDAsset
	if job.Node.Connection == "comfyui-3d" {
		views := map[string][]byte{}
		for k, img := range job.Views {
			if len(img.Data) > 0 {
				views[k] = img.Data
			}
		}
		if len(views) == 0 && len(job.Images) == 1 {
			views["front"] = job.Images[0].Data
		}
		if len(views) == 0 {
			return nil, errors.New(i18n.T("请连接一张输入图片"))
		}
		if job.Node.Model != "pixal3d" && (len(views) > 1 || len(views["front"]) == 0) {
			return nil, errors.New(i18n.T("请连接一张输入图片"))
		}
		if progress != nil {
			progress(i18n.T("正在本机生成"))
		}
		out, err := mgr.GenerateGeometryViews(ctx, cfg, job.Node.Model, views, boardComfyOptions(job.Node.Params), job.Node.Params.Geometry)
		if err != nil {
			return nil, err
		}
		files = []agent.ThreeDAsset{{Format: "glb", Data: out.Data}}
	} else {
		s, err := settings(job.Node)
		if err != nil {
			return nil, err
		}
		fingerprint := ""
		if job.Node.Task3D != nil {
			fingerprint = job.Node.Task3D.Credential
		}
		s, fingerprint, err = s.Pin3DKey(fingerprint)
		if err != nil {
			return nil, err
		}
		req := agent.ThreeDRequest{Prompt: job.Prompt, Options: job.Node.Params.Geometry}
		if job.Node.Params.Geometry.Input == "multi" {
			if len(job.Views) > 0 {
				req.ViewImages = map[string][]byte{}
				for k, img := range job.Views {
					if len(img.Data) > 0 {
						req.ViewImages[k] = img.Data
					}
				}
			} else if len(job.Images) == 1 {
				req.Image = job.Images[0].Data
			}
		} else {
			if len(job.Images) > 1 {
				return nil, errors.New(i18n.T("请连接一张输入图片"))
			}
			if len(job.Images) == 1 {
				req.Image = job.Images[0].Data
			}
		}
		if task := job.Node.Task3D; task != nil {
			if task.Connection != job.Node.Connection || task.Model != job.Node.Model || time.Since(time.Unix(task.Created, 0)) >= 24*time.Hour {
				return nil, errors.New(i18n.T("3D 任务已过期或连接已变化，请清除任务后重新生成"))
			}
			req.TaskID = task.ID
		}
		created := time.Now().Unix()
		if job.Node.Task3D != nil {
			created = job.Node.Task3D.Created
		}
		checkpointed := false
		files, err = s.Generate3D(ctx, req, func(id, status string) {
			if !checkpointed && job.Checkpoint3D != nil {
				checkpointed = true
				job.Checkpoint3D(model3d.Task{ID: id, Connection: job.Node.Connection, Model: job.Node.Model, Created: created, Credential: fingerprint})
			}
			if progress != nil {
				progress(i18n.T("正在等待云端 3D 任务"))
			}
		})
		if err != nil {
			return nil, err
		}
	}
	var out []editor.BoardAIMedia
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ext, mime := "."+f.Format, "application/octet-stream"
		if f.Format == "glb" {
			ext, mime = ".glb", "model/gltf-binary"
		}
		if f.Format == "obj" && bytes.HasPrefix(f.Data, []byte("PK\x03\x04")) {
			ext, mime = ".obj.zip", "application/zip"
		}
		rel, err := wa.host.writeAssetFor(d, path.Dir(d.rel), "generated-model"+ext, f.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, editor.BoardAIMedia{Output: whiteboard.AIOutput{Kind: "3d", Path: rel, MIME: mime, Prompt: job.Prompt}, Data: f.Data})
	}
	return out, nil
}

// remesh3D converts the connected model to quads with the downloaded
// AutoRemesher. The result is a new OBJ attachment; the source file stays.
func (wa *whiteboardAIFeature) remesh3D(ctx context.Context, d *document, job editor.BoardAIJob, progress func(string), root string) ([]editor.BoardAIMedia, error) {
	if job.Model3D == nil {
		return nil, errors.New(i18n.T("请连接一个 3D 模型"))
	}
	rt, ok := localresource.RemeshRuntime()
	if !ok {
		return nil, errors.New(i18n.T("此平台暂不支持本地重拓扑"))
	}
	if !localresource.Present(root, rt) {
		return nil, errors.New(i18n.T("请在设置的可选资源中下载 AutoRemesher"))
	}
	report := func(text string) {
		if progress != nil {
			progress(text)
		}
	}
	report(i18n.T("正在准备 3D 模型"))
	input, err := model3d.TriangleOBJ(ctx, job.Model3D.Data)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法读取 3D 模型 %s：%v"), job.Model3D.Name, err)
	}
	res, err := localresource.Remesh(ctx, root, input, job.Node.Params.Remesh, func(p int) { report(fmt.Sprintf(i18n.T("正在重拓扑 %d%%"), p)) })
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rel, err := wa.host.writeAssetFor(d, path.Dir(d.rel), "remeshed-model.obj", res.Data)
	if err != nil {
		return nil, err
	}
	s := res.Stats
	summary := fmt.Sprintf(i18n.T("四边面 %d，其他面 %d，顶点 %d"), s.Quads, s.Faces-s.Quads, s.Vertices)
	return []editor.BoardAIMedia{{Output: whiteboard.AIOutput{Kind: "3d", Path: rel, MIME: "model/obj", Text: summary}, Data: res.Data}}, nil
}
