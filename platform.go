package main

import goruntime "runtime"

func (a *App) GetPlatform() string {
	return goruntime.GOOS
}
