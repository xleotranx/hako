// Package hako is the root of a library that lets people build small native
// Mac apps by describing them. The work is in its packages:
//
//   - builder asks a model for an app, and has it checked and corrected.
//   - miniapp runs and draws an app with native components.
//   - openui reads and runs OpenUI Lang, the language that apps are written in.
//   - llm talks to the model.
//
// cmd/hako is the Mac app on top of them.
package hako
