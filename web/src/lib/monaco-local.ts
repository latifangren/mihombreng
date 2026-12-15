// Bundle Monaco locally instead of loading it from the jsDelivr CDN
// (@monaco-editor/loader's default). The router WebUI must work with no
// internet access, so the editor, its YAML language and its worker are
// all embedded in the build.
import * as monaco from "monaco-editor/esm/vs/editor/editor.api";
import "monaco-editor/esm/vs/basic-languages/yaml/yaml.contribution";
import { loader } from "@monaco-editor/react";
import editorWorker from "monaco-editor/esm/vs/editor/editor.worker?worker";

self.MonacoEnvironment = {
  getWorker: () => new editorWorker(),
};

loader.config({ monaco });

export { monaco };
