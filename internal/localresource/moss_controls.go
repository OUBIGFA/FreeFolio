package localresource

func mossControls() []NativeControl {
	out := []NativeControl{
		{Key: "moss.mode", Label: "语音采样模式", Kind: "COMBO", Default: "fixed", Choices: []string{"fixed", "full", "greedy"}},
		{Key: "moss.threads", Label: "CPU 线程", Kind: "INT", Default: 4, Min: 1, Max: 64, Step: 1},
		{Key: "moss.max_frames", Label: "每段最大音频帧", Kind: "INT", Default: 375, Min: 1, Max: 1500, Step: 1},
		{Key: "moss.chunk_tokens", Label: "每段文字 token", Kind: "INT", Default: 75, Min: 1, Max: 250, Step: 1},
		{Key: "moss.streaming", Label: "分块解码音频", Kind: "BOOLEAN", Default: true},
		{Key: "moss.text_temperature", Label: "文字采样温度", Kind: "FLOAT", Default: 1.0, Min: .01, Max: 3, Step: .05},
		{Key: "moss.text_top_p", Label: "文字 Top-p", Kind: "FLOAT", Default: 1.0, Min: .01, Max: 1, Step: .01},
		{Key: "moss.text_top_k", Label: "文字 Top-k", Kind: "INT", Default: 50, Min: 0, Max: 16384, Step: 1},
		{Key: "moss.audio_temperature", Label: "音频采样温度", Kind: "FLOAT", Default: .8, Min: .01, Max: 3, Step: .05},
		{Key: "moss.audio_top_p", Label: "音频 Top-p", Kind: "FLOAT", Default: .95, Min: .01, Max: 1, Step: .01},
		{Key: "moss.audio_top_k", Label: "音频 Top-k", Kind: "INT", Default: 25, Min: 0, Max: 1024, Step: 1},
		{Key: "moss.repetition_penalty", Label: "音频重复惩罚", Kind: "FLOAT", Default: 1.2, Min: 1, Max: 3, Step: .05},
	}
	return out
}
