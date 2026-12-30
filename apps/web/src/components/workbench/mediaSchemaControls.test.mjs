import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import ts from "typescript";
import { clampGenerationCount } from "../../lib/clientIssueFixes.ts";
import { MULTIMEDIA_TEMPLATES, applyMultimediaTemplate, configureZexUploadProfile } from "../../../../admin/src/lib/multimedia-templates.ts";
import { buildVideoTaskParams, selectVideoTaskMedia, parseVideoRuntime, videoReferenceCapacity, acceptsVideoReferenceImages, referenceImageRejection, openReferenceUpload, finishReferenceUpload, videoOptionSchema, videoSelectionError, videoDurationScale, schemaCountConfig, enumLabel, schemaFieldEntries, isTopPlacementField, canonicalVideoSize, isSizeBasedVideoProfile, invalidVideoReferences } from "../../../../../packages/shared-types/src/videoModel.ts";
const referenceUploadFns = { acceptsVideoReferenceImages, referenceImageRejection, openReferenceUpload, finishReferenceUpload };

function sourceFile(path) {
  return ts.createSourceFile(path, readFileSync(new URL(path, import.meta.url), "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
}
function findNode(source, predicate) {
  let found;
  function visit(node) { if (!found && predicate(node)) found = node; if (!found) ts.forEachChild(node, visit); }
  visit(source);
  assert.ok(found);
  return found;
}
function execute(text, context) {
  vm.runInNewContext(ts.transpileModule(text, { compilerOptions: { target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS } }).outputText, context);
}
function elements(node) {
  if (Array.isArray(node)) return node.flatMap(elements);
  if (!node || typeof node !== "object") return [];
  return [node, ...elements(node.props?.children)];
}
const React = { Fragment: "fragment", createElement: (type, props, ...children) => ({ type, props: { ...props, children } }) };

test("video Agent submits only active media without restoring stale schema values", () => {
  const source = sourceFile("AgentWorkspace.tsx");
  const context = {
    isVideoGeneration: true, params: { generation_mode: "text", reference_images: ["stale"], reference_videos: ["old-video"] },
    videoMedia: { first_frame: null, last_frame: null, reference_images: [{ url: "hidden", public_id: "hidden-id" }], reference_videos: [], reference_audios: [] },
    generationModel: { runtime_rule: { upstream: { adapter: "zex_video" } } },
    useMemo: fn => fn(), selectVideoTaskMedia, buildVideoTaskParams, productImage: null,
  };
  for (const name of ["selectedVideoMedia", "videoParams", "imageURL", "referenceAssetIds"]) {
    execute(`var ${findNode(source, n => ts.isVariableDeclaration(n) && n.name.getText(source) === name).getText(source)};`, context);
  }
  const inputs = findNode(source, n => ts.isPropertyAssignment(n) && n.name.getText(source) === "inputs" && ts.isObjectLiteralExpression(n.initializer));
  const spread = inputs.initializer.properties.find(n => ts.isSpreadAssignment(n) && n.getText(source).includes("isVideoGeneration ? videoParams"));
  assert.ok(spread, "video inputs must use cleaned videoParams instead of restoring params");
  execute(`var submitted = { ${spread.getText(source)} };`, context);
  assert.equal(context.submitted.reference_images, undefined);
  assert.equal(context.submitted.reference_videos, undefined);
  assert.equal(context.imageURL, "");
  assert.equal(context.referenceAssetIds.length, 0);
});

test("admin Zex reference maximum updates the effective image slot without changing native frame limits", () => {
  const source = sourceFile("../../../../admin/src/app/admin/models/page.tsx");
  const context = { safeParseJson: (text, fallback) => { try { return JSON.parse(text); } catch { return fallback; } } };
  for (const name of ["getVideoRule", "setVideoRule"]) {
    const declaration = findNode(source, n => ts.isVariableDeclaration(n) && n.name.getText(source) === name);
    execute(`var ${declaration.getText(source)};`, context);
  }
  const runtime = adapter => JSON.stringify({ upstream: { adapter }, video: { max_reference_images: 9, max_reference_total: 9, reference_images: { key: "custom_images", max: 1 }, frames: { first: { max: 1 }, last: { max: 1 } } } });
  const corrected = JSON.parse(context.setVideoRule(runtime("zex_video"), { max_reference_images: 9 }));
  assert.equal(corrected.video.reference_images.max, 9);
  assert.equal(corrected.video.reference_images.key, "custom_images");
  assert.equal(corrected.video.max_reference_total, 9);
  assert.equal(corrected.video.frames.first.max, 1);
  assert.equal(corrected.video.frames.last.max, 1);
  const limited = JSON.parse(context.setVideoRule(JSON.stringify(corrected), { max_reference_images: 4 }));
  assert.equal(limited.video.reference_images.max, 4);
  assert.equal(JSON.parse(context.setVideoRule(runtime("zex_video"), { ref_slot_max: 3 })).video.max_reference_images, 3);
  assert.equal(JSON.parse(context.setVideoRule(runtime("native_media"), { max_reference_images: 9 })).video.reference_images.max, 1);
});

test("Zex toolbar keeps the asset library and role selector in every mode and routes picks to the selected material slots", () => {
  const source = sourceFile("ModelWorkspace.tsx");
  const branch = findNode(source, n => ts.isConditionalExpression(n) && n.condition.getText(source) === "(isGatewayVideo || isAliyunMultimodal || isAliyunHappyHorse)");
  const item = url => ({ url, name: url, public_id: url });
  for (const [mode, wanted] of [["text", ["all"]], ["first_frame", ["first_frame"]], ["first_last", ["first_frame", "last_frame"]], ["image", ["reference_images"]], ["audio", ["reference_audios"]], ["video_audio", ["reference_videos", "reference_audios"]], ["image_video_audio", ["reference_images", "reference_videos", "reference_audios"]]]) {
    let media = { first_frame: item("first"), last_frame: item("last"), reference_images: [item("image")], reference_videos: [], reference_audios: [] };
    const context = { React, ChatTopTools: "tools", isGatewayVideo: true, videoMaterialMode: mode, bottom: {}, setBottom() {}, videoMedia: media, veoFirstFrameAssets: [media.first_frame], veoLastFrameAssets: [media.last_frame], videoConfig: { reference_images: { max: 4 }, reference_videos: { max: 2 }, reference_audios: { max: 1 } }, maxVideoAssetRefs: 4, t: k => k, setVideoMedia: update => { media = update(media); } };
    context.videoReferenceCapacity = videoReferenceCapacity;
    context.videoReferenceBudget = videoReferenceCapacity(context.videoConfig, media, mode);
    execute(`var tree = ${branch.whenTrue.getText(source)};`, context);
    const tools = elements(context.tree).filter(n => n.type === "tools");
    assert.equal(tools.filter(n => n.props.showRole !== false).length, 1, `${mode} must show the role selector exactly once`);
    const libraries = tools.filter(n => n.props.showAssets !== false);
    assert.equal(libraries.length, wanted.length, `${mode} must show the corresponding asset libraries`);
    libraries.forEach((library, index) => {
      const slot = wanted[index];
      if (slot === "all") { assert.equal(library.props.referencePickMode, undefined); return; }
      assert.equal(library.props.referencePickMode, true);
      assert.equal(library.props.referenceAssetKind || "image", slot === "reference_videos" ? "video" : slot === "reference_audios" ? "audio" : "image");
      library.props.onReferenceImagesChange([item(`picked-${slot}`)]);
      assert.equal((Array.isArray(media[slot]) ? media[slot][0] : media[slot]).url, `picked-${slot}`);
    });
  }
  // The current Seedance 2.5 template has no video/audio slots.
  const template = MULTIMEDIA_TEMPLATES.find(t => t.key === "zex_seedance_2_5");
  assert.ok(template);
  const runtime = parseVideoRuntime(JSON.parse(applyMultimediaTemplate({ new_api_model: "", new_api_extra_params: "{}", runtime_rule: "{}" }, template.key).runtime_rule));
  assert.equal(runtime.reference_videos.max, 0);
  assert.equal(runtime.reference_audios.max, 0);
});

test("video toolbar honors configured material labels and descriptions over generic translations", () => {
  const source = sourceFile("video/VideoOptionToolbar.tsx");
  const ctx = { FIELD_DESC_KEY: { generation_mode: "generic-mode" }, enumLabel: (prop,value)=>prop.enumLabels?.[value] || String(value) };
  for (const name of ["optionLabel", "fieldDesc"]) {
    const declaration = findNode(source, n=>ts.isFunctionDeclaration(n) && n.name?.text===name);
    execute(declaration.getText(source),ctx);
  }
  const t = key=>key.endsWith(".reference") ? "参考图" : "通用说明";
  assert.equal(ctx.optionLabel(t,s=>s,"generation_mode",{enumLabels:{reference:"自由参考组合"}},"reference"),"自由参考组合");
  assert.equal(ctx.fieldDesc(t,s=>s,"generation_mode",{description:"选择参考素材组合，上传对应素材。"}),"选择参考素材组合，上传对应素材。");
});

test("optionLabel_missingTranslation_keepsRawRatioAndResolution", () => {
  const source = sourceFile("video/VideoOptionToolbar.tsx");
  const ctx = { enumLabel: (prop, value) => prop.enumLabels?.[String(value)] || String(value ?? "") };
  execute(findNode(source, n => ts.isFunctionDeclaration(n) && n.name?.text === "optionLabel").getText(source), ctx);
  const t = (key) => key === "video.option.ratio.adaptive" ? "智能适配" : "";
  assert.equal(ctx.optionLabel(t, s => s, "ratio", { enum: ["16:9", "9:16", "1:1"] }, "16:9"), "16:9");
  assert.equal(ctx.optionLabel(t, s => s, "resolution", { enum: ["720p", "1080p"] }, "720p"), "720p");
  assert.equal(ctx.optionLabel(t, s => s, "ratio", {}, "adaptive"), "智能适配");
});

test("existing system asset dialog filters the requested media kind and confirms into the reference callback", () => {
  const source = sourceFile("BottomBar.tsx");
  const dialog = findNode(source, n => ts.isJsxSelfClosingElement(n) && n.tagName.getText(source) === "SystemAssetLibraryDialog");
  for (const kind of ["image", "video", "audio"]) {
    let picks;
    const context = { React, SystemAssetLibraryDialog: "dialog", assetOpen: true, referencePickMode: true, referenceAssetKind: kind, assetLibraryLabel: "library", t: k => k, td: (k, fallback) => fallback, referenceImages: [], selectedAssets: [], maxReferenceImages: 2, referenceAssetsOnly: false, setAssetOpen() {}, onReferenceImagesChange: items => { picks = items; } };
    execute(`var tree = ${dialog.getText(source)};`, context);
    assert.equal(context.tree.props.kind, kind);
    assert.equal(context.tree.props.allowInspiration, kind === "image");
    context.tree.props.onConfirm([{ url: "picked", name: "picked", public_id: "asset-id", metadata: { duration: 5 } }]);
    assert.equal(picks[0].public_id, "asset-id");
    assert.equal(picks[0].duration_seconds, kind === "image" ? undefined : 5);
  }
});

test("Seedance reference uploads and asset picks share one mixed-media budget", async () => {
  const item = name => ({ url: `https://e.test/${name}`, name });
  const items = (kind, count) => Array.from({ length: count }, (_, i) => item(`${kind}${i}`));
  const runtime = { upstream: { adapter: "zex_video" }, video: { upload_profile: "seedance_2", max_reference_total: 9, reference_images: { max: 9 }, reference_videos: { max: 9 }, reference_audios: { max: 9 } } };
  const config = parseVideoRuntime(runtime);
  assert.equal(config.max_reference_total, 9);
  assert.equal(parseVideoRuntime({ upstream: { adapter: "zex_video" } }).max_reference_total, 9);
  assert.equal(parseVideoRuntime({}).max_reference_total, undefined);
  const media = { first_frame: null, last_frame: null, reference_images: items("image", 4), reference_videos: [], reference_audios: items("audio", 3) };
  let budget = videoReferenceCapacity(config, media, "image_audio");
  assert.equal(budget.total, 7);
  assert.equal(budget.remaining, 2);
  assert.equal(budget.reference_images, 6);
  assert.equal(budget.reference_audios, 5);
  assert.equal(videoReferenceCapacity(config, media, "image").reference_images, 9, "hidden audio must not consume the active mode's budget");
  assert.equal(videoReferenceCapacity(config, { ...media, reference_audios: items("audio", 5) }, "image_audio").remaining, 0);
  assert.equal(videoReferenceCapacity(config, { ...media, reference_audios: items("audio", 4) }, "image_audio").remaining, 1);
  budget = videoReferenceCapacity(config, { ...media, reference_videos: items("video", 2) }, "image_video_audio");
  assert.equal(budget.total, 9);
  assert.equal(budget.remaining, 0);
  const uploadSource = sourceFile("video/VideoUploadArea.tsx");
  const alerts = [];
  let uploads = 0;
  const context = { exports: {}, React, useState: () => [false, () => {}], useI18n: () => ({ t: key => key, ts: key => key }), videoReferenceCapacity, ...referenceUploadFns, ArrowRight: "arrow", Film: "film", Music2: "music", Plus: "plus", UserRound: "portrait", X: "close", SeedancePortraitDialog: "portrait-dialog", alert: message => alerts.push(message), uploadAsset: async file => { uploads++; return { url: file.name, name: file.name }; } };
  execute(uploadSource.statements.filter(n => !ts.isImportDeclaration(n)).map(n => n.getText(uploadSource)).join("\n"), context);
  const grokConfig = { ...config, upload_profile: "aliyun_multimodal", max_reference_total: 7, reference_images: { max: 7 }, reference_videos: { max: 0 }, reference_audios: { max: 0 } };
  const grokTree = context.VideoUploadArea({ config: grokConfig, media: { ...media, reference_audios: [] }, mode: "reference", showBudgetNotice: false, onChange() {} });
  assert.equal(elements(grokTree).some(n => n.props?.role === "status"), false, "Grok reference upload keeps its capacity without a duplicate quota notice");
  assert.equal(elements(grokTree).some(n => n.type === "arrow"), false, "image-only reference groups have no dangling media arrows");
  for (const mode of ["image", "video", "image_audio", "image_video", "video_audio", "image_video_audio"]) {
    const modeTree = context.VideoUploadArea({ config, media, mode, onChange() {} });
    assert.equal(elements(modeTree).some(n => n.props?.role === "status"), mode !== "image" && mode !== "video", `${mode} shows the shared quota notice only for mixed materials`);
  }
  const referenceEntry = (tree) => elements(tree).find(n => n.type === context.ReferenceContentEntry);
  const expandReference = (tree) => elements(context.ReferenceContentEntry(referenceEntry(tree).props));
  const imageInput = (tree) => expandReference(tree).find(n => n.type === "input" && String(n.props.accept || "").includes("image/png"));
  for (const mode of ["image", "image_audio", "image_video", "image_video_audio"]) {
    const empty = { first_frame: null, last_frame: null, reference_images: [], reference_videos: [], reference_audios: [] };
    const modeTree = context.VideoUploadArea({ config, media: empty, mode, onChange() {} });
    const entry = referenceEntry(modeTree);
    assert.equal(elements(modeTree).filter(n => n.type === entry.type).length, 1, `${mode} has one reference-content entry`);
    assert.equal(entry.props.imageMax, 9, `${mode} must allow multiple reference images`);
    assert.equal(imageInput(modeTree).props.multiple, true, `${mode} enables batch selection on the first upload`);
    assert.equal(elements(modeTree).some(n => n.type === context.EmptyUploadBox), false, `${mode} does not split image, video, and audio into separate boxes`);
  }
  const frame = context.FrameSlot({ label: "first", image: null, uploading: false, onUpload() {} });
  assert.equal(context.EmptyUploadBox(frame.props).props.children.find(n => n?.type === "input").props.multiple, undefined, "frame upload stays single-image");
  let updated;
  const tree = context.VideoUploadArea({ config, media, mode: "image_audio", onChange: next => { updated = next; } });
  const entry = referenceEntry(tree);
  assert.equal(entry.props.imageMax, 6);
  const upload = (files) => imageInput(tree).props.onChange({ target: { files, value: "" } });
  await upload([{ name: "a.png", type: "image/png" }, { name: "b.png", type: "image/png" }, { name: "c.png", type: "image/png" }]);
  assert.equal(uploads, 0, "reject excess batch before uploading assets");
  assert.equal(alerts.length, 1);
  await upload([{ name: "a.png", type: "image/png" }, { name: "b.png", type: "image/png" }]);
  assert.equal(updated.reference_images.length + updated.reference_audios.length, 9);
  const fullTree = context.VideoUploadArea({ config, media: updated, mode: "image_audio", onChange() {} });
  assert.equal(expandReference(fullTree).some(n => n.type === "input" && String(n.props.accept || "").includes("audio")), false, "no audio add slot when combined budget is full");
  assert.equal(referenceEntry(fullTree).props.imageMax, 6);
  const toolbarSource = sourceFile("ModelWorkspace.tsx");
  const branch = findNode(toolbarSource, n => ts.isConditionalExpression(n) && n.condition.getText(toolbarSource) === "(isGatewayVideo || isAliyunMultimodal || isAliyunHappyHorse)");
  let current = media;
  const toolbar = { React, ChatTopTools: "tools", isGatewayVideo: true, videoMaterialMode: "image_audio", bottom: {}, setBottom() {}, videoMedia: media, videoConfig: config, videoReferenceBudget: videoReferenceCapacity(config, media, "image_audio"), videoReferenceCapacity, t: key => key, setVideoMedia: update => { current = update(current); } };
  execute(`var tree = ${branch.whenTrue.getText(toolbarSource)};`, toolbar);
  const libraries = elements(toolbar.tree).filter(n => n.type === "tools" && n.props.referencePickMode);
  assert.deepEqual(libraries.map(n => n.props.maxReferenceImages), [6, 5]);
  libraries[0].props.onReferenceImagesChange(items("chosen", 6));
  libraries[1].props.onReferenceImagesChange(items("audio", 5));
  assert.equal(current.reference_images.length + current.reference_audios.length, 9, "confirming an older asset picker rechecks the latest shared budget");
  const assetSource = sourceFile("SystemAssetLibraryDialog.tsx");
  const toggle = findNode(assetSource, n => ts.isVariableDeclaration(n) && n.name.getText(assetSource) === "toggle");
  let selected = [];
  const picker = { disabled: new Set(), draft: [], maxSelected: 0, keyOf: item => item.url, setDraft: update => { selected = typeof update === "function" ? update(selected) : update; } };
  execute(`var ${toggle.getText(assetSource)};`, picker);
  picker.toggle(item("blocked"));
  assert.equal(selected.length, 0, "a full shared budget must not allow an extra asset through the single-select branch");
});

test("existing upload components and submitted materials follow the selected Zex shape and mode", () => {
  const source = sourceFile("video/VideoUploadArea.tsx");
  const ctx = {exports:{},React,useState:()=>[false,()=>{}],useI18n:()=>({t:k=>k,ts:k=>k}),videoReferenceCapacity,...referenceUploadFns,ArrowRight:"arrow",Film:"film",Music2:"music",Plus:"plus",UserRound:"portrait",X:"close",SeedancePortraitDialog:"portrait-dialog"};
  execute(source.statements.filter(n=>!ts.isImportDeclaration(n)).map(n=>n.getText(source)).join("\n"),ctx);
  const template=MULTIMEDIA_TEMPLATES.find(t=>t.key==="zex_seedance_2_0");
  const form=applyMultimediaTemplate({new_api_model:"",new_api_extra_params:"{}",runtime_rule:"{}"},template.key);
  const item=url=>({url,name:url,public_id:url});
  const media={first_frame:item("first"),last_frame:item("last"),reference_images:[item("ref")],reference_videos:[item("video")],reference_audios:[item("audio")]};
  for(const [profile,mode,wantFrames,wantKinds] of [["aliyun_multimodal","first_last",2,[]],["seedance_2","first_last",2,[]],["seedance_2","image_audio",0,["reference_images","reference_audios"]],["multi_ref","first_frame",1,[]],["multi_ref","first_last",2,[]],["single_ref","first_last",2,[]],["multi_ref","reference",0,["reference_images"]],["multi_ref","text",0,[]]]) {
    const configured=configureZexUploadProfile(form,profile);
    const runtime=JSON.parse(configured.runtime_rule);
    const tree=ctx.VideoUploadArea({config:parseVideoRuntime(runtime),media,onChange:()=>{},mode});
    const nodes=elements(tree);
    assert.equal(nodes.filter(n=>n.type===ctx.FrameSlot).length,wantFrames);
    assert.equal(nodes.some(n=>n.type==="portrait"),false);
    if(mode==="text") assert.equal(tree,null);
    const payload=buildVideoTaskParams({generation_mode:mode,reference_images:["stale"],first_frame:"stale",last_frame:"stale"},media,runtime);
    const active=selectVideoTaskMedia({generation_mode:mode},media,runtime);
    assert.equal(active.first_frame?.public_id,wantFrames ? "first":undefined);
    assert.equal(active.last_frame?.public_id,wantFrames===2 ? "last":undefined);
    for(const key of ["reference_images","reference_videos","reference_audios"]) assert.equal(active[key].length,wantKinds.includes(key) ? 1 : 0);
    for(const key of ["reference_images","reference_videos","reference_audios"]) assert.equal(key in payload,wantKinds.includes(key));
    assert.equal(payload.first_frame,wantFrames ? "first":undefined);
    assert.equal(payload.last_frame,wantFrames===2 ? "last":undefined);
    if(wantKinds.includes("reference_images")) assert.deepEqual(payload.reference_images,["ref"]);
  }
  const agent=sourceFile("AgentWorkspace.tsx");
  const modeDeclaration=findNode(agent,n=>ts.isVariableDeclaration(n) && n.name.getText(agent)==="videoMaterialMode");
  for(const [adapter,profile,wantMode] of [["zex_video","multi_ref","first_last"],["native_media","multi_ref",undefined],["volcengine_seedance_2","seedance_2","first_last"]]) {
    const modeContext={generationModel:{runtime_rule:{upstream:{adapter}}},videoConfig:{upload_profile:profile},params:{generation_mode:"first_last"}};
    execute(`var ${modeDeclaration.getText(agent)};`,modeContext);
    assert.equal(modeContext.videoMaterialMode,wantMode);
  }
  assert.ok(ctx.VideoUploadArea({config:{upload_profile:"multi_ref",max_reference_images:4},media,onChange:()=>{}}));
});

test("MiniMax material combinations hide inactive stale uploads and submit only selected kinds", () => {
  const source = sourceFile("video/VideoUploadArea.tsx");
  const ctx = {exports:{},React,useState:()=>[false,()=>{}],useI18n:()=>({t:k=>k,ts:k=>k}),videoReferenceCapacity,...referenceUploadFns,ArrowRight:"arrow",Film:"film",Music2:"music",Plus:"plus",UserRound:"portrait",X:"close",SeedancePortraitDialog:"portrait-dialog"};
  execute(source.statements.filter(n=>!ts.isImportDeclaration(n)).map(n=>n.getText(source)).join("\n"),ctx);
  for (const key of ["zex_minimax_h3", "zex_minimax_h3_max"]) {
    const runtime = MULTIMEDIA_TEMPLATES.find(t=>t.key===key).runtime;
    const item = url=>({url,name:url});
    const media = {first_frame:item("first"),last_frame:item("last"),reference_images:[item("image")],reference_videos:[item("video")],reference_audios:[item("audio")]};
    for (const mode of ["text","image","video","audio","image_audio","image_video","video_audio","image_video_audio","reference"]) {
      const nodes = elements(ctx.VideoUploadArea({config:parseVideoRuntime(runtime),media,onChange(){},mode}));
      const entry = nodes.find(n => n.type === ctx.ReferenceContentEntry);
      const visibleNodes = entry ? elements(ctx.ReferenceContentEntry(entry.props)) : nodes;
      const payload = buildVideoTaskParams({generation_mode:mode},media,runtime);
      assert.equal(nodes.some(n=>n.type===ctx.FrameSlot),false);
      const activeKinds = ["image", "video", "audio"].filter(kind => mode === "reference" || mode.split("_").includes(kind));
      if (activeKinds.length) assert.equal(nodes.filter(n => n.type === ctx.ReferenceContentEntry).length, 1, `${key}/${mode} uses one reference-content entry`);
      for (const [kind,slot] of [["image","reference_images"],["video","reference_videos"],["audio","reference_audios"]]) {
        const active = activeKinds.includes(kind);
        const visible = kind==="image" ? visibleNodes.some(n=>n.type===ctx.FilledImageCard) : visibleNodes.some(n=>n.type===ctx.FilledFileCard && n.props.kind===kind);
        assert.equal(visible,active,`${key}/${mode}/${kind}`);
        assert.equal(slot in payload,active);
      }
      assert.equal(payload.first_frame,undefined);
      assert.equal(payload.last_frame,undefined);
      assert.equal(videoReferenceCapacity(parseVideoRuntime(runtime),media,mode).total, mode==="reference" ? 3 : mode==="text" ? 0 : mode.split("_").length);
    }
  }
});

test("real numeric schema controls allow decimals, omit cleared optional seeds and retain integer errors for validation", () => {
  const source = sourceFile("SchemaForm.tsx");
  const context = { exports: {}, React, useI18n: () => ({ ts: (value) => value }) };
  execute(source.statements.filter((node) => !ts.isImportDeclaration(node)).map((node) => node.getText(source)).join("\n"), context);
  for (const [type, step] of [["number", "any"], ["integer", 1]]) {
    const changes = [];
    const tree = context.SchemaForm({ schema: { properties: { seed: { type, title: "种子" } } }, values: {}, onChange: (next) => changes.push(next) });
    const input = elements(tree).find((node) => node.type === "input");
    assert.equal(input.props.step, step);
    assert.ok(input.props.className.includes("dark:"));
    input.props.onChange({ target: { value: "" } });
    assert.equal(changes[0].seed, undefined);
    assert.equal(JSON.stringify(changes[0]), "{}");
    input.props.onChange({ target: { value: "2.5" } });
    assert.equal(changes[1].seed, 2.5);
  }
});

test("actual image count menu supports MiniMax 1-9 and obeys custom-count restrictions", () => {
  const source = sourceFile("ImageGenerationToolbar.tsx");
  const changes = [];
  const context = { exports: {}, React, useMemo: (fn) => fn(), useState: () => ["9", () => {}], useI18n: () => ({ t: (key) => key, ts: (key) => key }), Grid3X3: "icon", FileText: "icon", Settings: "icon", MediaOptionMenu: "menu", MediaMenuOption: "option" };
  execute(source.statements.filter((node) => !ts.isImportDeclaration(node)).map((node) => node.getText(source)).join("\n"), context);
  const props = { count: 1, onCountChange: (n) => changes.push(n), ratio: "1:1", onRatioChange: () => {}, imageSize: "1K", onImageSizeChange: () => {}, countOptions: [1, 2, 3, 4], countMax: 9, showSizeTier: false };
  const countMenu = elements(context.ImageGenerationToolbar(props)).find((node) => node.type === "menu");
  const menu = elements(countMenu.props.children[0](() => {}));
  assert.equal(menu.find((node) => node.type === "input").props.max, 9);
  menu.find((node) => node.type === "button").props.onClick();
  assert.deepEqual(changes, [9]);
  assert.equal(context.buildImageGenerationParams({ count: 9, ratio: "1:1" }).n, 9);
  const restricted = elements(context.ImageGenerationToolbar({ ...props, countAllowCustom: false })).find((node) => node.type === "menu");
  assert.equal(elements(restricted.props.children[0](() => {})).some((node) => node.type === "input"), false);
});

test("model-switch effect resets inherited image count to the new model default and maximum", () => {
  const source = sourceFile("ModelWorkspace.tsx");
  const block = findNode(source, (node) => ts.isIfStatement(node) && node.expression.getText(source) === "isImage" && node.thenStatement.getText(source).includes("setImageCount"));
  for (const [defaults, maximum, expected] of [[{}, 1, 1], [{ count: 9 }, 9, 9], [{ count: 9 }, 1, 1], [{ n: 3 }, 9, 3]]) {
    let count = 9;
    execute(block.getText(source), { isImage: true, defaults, model: { runtime_rule: {} }, imageCountMax: maximum, clampGenerationCount, imageAllowsAutoRatio: false, setImageCount: (value) => { count = value; }, setImageSize: () => {}, setImageRatio: () => {}, defaultImageSizeForConfig: () => "1K", normalizeRatio: (value) => value });
    assert.equal(count, expected);
  }
});

test("submit guards distinguish required first-frame video, optional first-frame and reference images", async () => {
  const source = sourceFile("ModelWorkspace.tsx");
  const handler = findNode(source, (node) => ts.isVariableDeclaration(node) && node.name.getText(source) === "handleMediaTask");
  const statements = handler.initializer.body.statements;
  const stop = statements.findIndex((node) => ts.isVariableStatement(node) && node.declarationList.declarations[0].name.getText(source) === "requestVersion");
  assert.ok(stop > 0);
  const prefix = statements.slice(0, stop).map((node) => node.getText(source)).join("\n");
  for (const [overrides, expected, expectedUpgrade = false] of [
    [{ resolutionLock: () => "locked", params: { resolution: "1080p" } }, false, true],
    [{ isVideo: false, isImage: true, tierAtLimit: true }, false, true],
    [{ videoConfig: { upload_profile: "first_frame", min_reference_images: 1 }, workbenchInputSchema: { required: ["first_frame"] }, videoMedia: { first_frame: { url: "test-image" }, reference_images: [] } }, true],
    [{ videoConfig: { upload_profile: "first_frame", min_reference_images: 1 }, workbenchInputSchema: { required: ["first_frame"] } }, false],
    [{ videoConfig: { upload_profile: "first_frame", min_reference_images: 0 } }, true],
    [{ videoConfig: { upload_profile: "multi_ref", min_reference_images: 1 } }, false],
    [{ videoConfig: { upload_profile: "multi_ref", min_reference_images: 1 }, videoMedia: { reference_images: [{ url: "test-image" }] } }, true],
    [{ prompt: "", videoConfig: { upload_profile: "multi_ref", min_reference_images: 1, prompt_required: false }, videoMedia: { reference_images: [{ url: "test-image" }] } }, true],
    [{ isGatewayVideo: true, videoMaterialMode: "first_frame", videoMedia: { reference_images: [], reference_videos: [], reference_audios: [] } }, false],
    [{ isGatewayVideo: true, videoMaterialMode: "first_frame", videoMedia: { first_frame: { url: "first.png" }, reference_images: [], reference_videos: [], reference_audios: [] } }, true],
    [{ isGatewayVideo: true, videoMaterialMode: "reference", videoMedia: { reference_images: [], reference_videos: [], reference_audios: [{ url: "ref.mp3" }] } }, true],
    [{ videoReferenceBudget: { total: 10, limit: 9 } }, false],
    [{ videoMentionsEnabled: true, prompt: "参考@图片2", promptReferences: [{ kind: "image", index: 1, url: "a" }] }, false],
    [{ videoMentionsEnabled: true, prompt: "参考@图片1", promptReferences: [{ kind: "image", index: 1, url: "a" }] }, true],
    [{ isVideo: false, isImage: true, imageRuntime: { min_reference_images: 1 }, refImages: [] }, false],
    [{ isVideo: false, isAudio: true, workbenchInputSchema: { required: ["voice"], properties: { voice: { type: "string", title: "音色 ID" } } }, params: { voice: " " } }, false],
    [{ isVideo: false, isAudio: true, workbenchInputSchema: { required: ["voice"], properties: { voice: { type: "string", title: "音色 ID" } } }, params: { voice: "voice-id" } }, true],
  ]) {
    const composerErrors = [];
    const context = { videoMentionsEnabled: false, promptReferences: [], invalidVideoReferences, videoSelectionError, isVideo: true, isAudio: false, isImage: false, prompt: "test prompt", videoConfig: {}, audioConfig: {}, imageRuntime: {}, workbenchInputSchema: {}, params: {}, schemaProperties: (schema) => schema.properties || {}, videoMedia: { reference_images: [] }, refImages: [], isMiniMaxH3: false, isGatewayVideo: false, videoMaterialMode: "text", isAliyunMultimodal: false, isAliyunHappyHorse: false, isVeoFramePair: false, isVeoReference: false, isOmniReference: false, t: (key) => key, ts: (key) => key, setComposerError: (message) => composerErrors.push(message), ...overrides };
    const upgrades = [];
    context.resolutionLock ??= () => null;
    context.tierAtLimit ??= false;
    context.td = (_key, fallback) => fallback;
    context.setTierUpgrade = (upgrade) => upgrades.push(upgrade);
    context.videoReferenceBudget ||= { total: 0, limit: undefined };
    execute(`async function validate() { ${prefix}\nreturn true; }`, context);
    assert.equal(await context.validate(), expected ? true : undefined);
    assert.deepEqual(upgrades, [expectedUpgrade]);
    assert.equal(composerErrors.length, 1);
    assert.equal(composerErrors[0] === "", expected);
  }
});

test("custom audio/video scalar fields use the existing accessible themed SchemaForm", () => {
  for (const path of ["audio/AudioOptionToolbar.tsx", "video/VideoOptionToolbar.tsx"]) {
    const source = ts.createSourceFile(path, readFileSync(new URL(path, import.meta.url), "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    const render = source.statements.find((node) => ts.isFunctionDeclaration(node) && node.name?.text === "renderFieldControl");
    const SchemaForm = () => null;
    const context = { SchemaForm, React: { createElement: (type, props) => ({ type, props }) } };
    vm.runInNewContext(ts.transpileModule(render.getText(source), { compilerOptions: { target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.React } }).outputText, context);
    for (const prop of [{ type: "number", title: "语速", minimum: 0.25 }, { type: "string", title: "音色 ID" }]) {
      const changes = [];
      const element = context.renderFieldControl("custom", prop, undefined, (key, value) => changes.push([key, value]));
      assert.equal(element.type, SchemaForm);
      assert.equal(element.props.schema.properties.custom, prop);
      element.props.onChange({ custom: prop.type === "number" ? 1.2 : "voice-id" });
      assert.deepEqual(changes, [["custom", prop.type === "number" ? 1.2 : "voice-id"]]);
    }
  }
});

test("advanced schema controls preserve boolean enums, textarea widgets, steps and structured values", () => {
  const source = sourceFile("SchemaForm.tsx");
  const ctx = { exports: {}, React, useI18n: () => ({ ts: s => s }) };
  execute(source.statements.filter(n => !ts.isImportDeclaration(n)).map(n => n.getText(source)).join("\n"), ctx);
  const props = {
    enabled: { type: "boolean", enum: [true, false], default: true },
    speed: { type: "number", minimum: 0.5, maximum: 2, multipleOf: 0.25 },
    note: { type: "string", "x-widget": "textarea", placeholder: "custom hint", minLength: 2, maxLength: 20, description: "custom help" },
    options: { type: "object", default: { a: 1 } },
  };
  const changes = [];
  const nodes = elements(ctx.SchemaForm({ schema: { properties: props }, values: {}, onChange: next => changes.push(next) }));
  nodes.find(n => n.type === "select").props.onChange({ target: { value: "false" } });
  assert.equal(changes[0].enabled, false);
  const number = nodes.find(n => n.type === "input" && n.props.type === "number");
  assert.deepEqual([number.props.min, number.props.max, number.props.step], [0.5, 2, 0.25]);
  const textarea = nodes.find(n => n.type === "textarea" && n.props.placeholder === "custom hint");
  assert.deepEqual([textarea.props.minLength, textarea.props.maxLength], [2, 20]);
  assert.ok(nodes.some(n => n.props?.title === "custom help"));
  const json = nodes.find(n => n.type === "textarea" && n.props.value.includes('"a"'));
  json.props.onChange({ target: { value: '{"a":2}' } });
  assert.equal(changes[1].options.a, 2);
  assert.equal(enumLabel({ enum: [true, false], "x-enum-labels": ["Yes", "No"] }, false), "No");
});

test("schema count menus narrow runtime capabilities and enforce ranges and custom permissions", () => {
  const runtime = { count_options: [1, 3, 5, 10], count_max: 10, count_allow_custom: true };
  assert.deepEqual(schemaCountConfig({ enum: [2, 4, 12], maximum: 8 }, runtime), { options: [2, 4], minimum: 1, maximum: 8, step: 1, allowCustom: false });
  assert.deepEqual(schemaCountConfig({ enum: [2, 3, 5], "x-allow-custom": true }, { ...runtime, count_allow_custom: false }).options, [3, 5]);
  assert.equal(schemaCountConfig({ enum: [1, 3], "x-allow-custom": true }, runtime).allowCustom, true);
  assert.deepEqual(schemaCountConfig({ minimum: 2, maximum: 8, multipleOf: 2 }, runtime).options, []);
});

test("video menus honor custom titles, explicit select widgets and top order", () => {
  const source = sourceFile("video/VideoOptionToolbar.tsx");
  const ctx = { exports: {}, React, schemaFieldEntries, isTopPlacementField, videoOptionSchema, videoDurationScale, FIELD_TITLE_KEY: { duration: "generic" }, useI18n: () => ({ t: s => s, ts: s => s }), SchemaForm: "form", renderFieldControl: (key) => key };
  execute(findNode(source, n => ts.isFunctionDeclaration(n) && n.name?.text === "fieldTitle").getText(source), ctx);
  assert.equal(ctx.fieldTitle(s => s, s => s, "duration", { title: "自定义时长" }), "自定义时长");
  execute(findNode(source, n => ts.isFunctionDeclaration(n) && n.name?.text === "VideoTopControls").getText(source), ctx);
  const tree = ctx.VideoTopControls({ schema: { properties: { priority: { "x-placement": "top", "x-order": 9 }, generate_audio: { "x-placement": "top", "x-order": 1 } } }, values: {}, onChange() {} });
  assert.deepEqual(elements(tree).filter(n => n.type === "span").map(n => n.props.children[0]), ["generate_audio", "priority"]);
  execute(findNode(source, n => ts.isFunctionDeclaration(n) && n.name?.text === "renderFieldControl").getText(source), ctx);
  assert.equal(ctx.renderFieldControl("duration", { type: "integer", enum: [5, 10], "x-widget": "select" }, 5, () => {}).type, "form");
  Object.assign(ctx, {
    React,
    videoDurationScale,
    iconFor: () => "icon",
    fieldTitle: (_t, _ts, _key, prop) => prop.title || "duration",
    fieldDesc: () => "desc",
    MediaOptionMenu: ({ activeLabel, children }) => ({ type: "menu", props: { activeLabel, children: children(() => {}) } }),
  });
  const picked = [];
  const slider = ctx.renderFieldControl("duration", { type: "integer", minimum: 4, maximum: 15, multipleOf: 1, default: 5, "x-widget": "slider", title: "时长" }, 8, (key, val) => picked.push([key, val]));
  assert.equal(slider.props.activeLabel, "8s");
  const panel = elements(slider.props.children[0]());
  const range = panel.find((node) => node.type === "input" && node.props.type === "range");
  assert.deepEqual([range.props.min, range.props.max, range.props.step, range.props.value], [4, 15, 1, 8]);
  range.props.onChange({ target: { value: "12" } });
  assert.deepEqual(picked, [["duration", 12]]);
});

test("size-based video display retains a configured subset and presentation instead of expanding it", () => {
  const source = sourceFile("ModelWorkspace.tsx");
  const ctx = { canonicalVideoSize, isSizeBasedVideoProfile, invalidVideoReferences };
  execute(findNode(source, n => ts.isFunctionDeclaration(n) && n.name?.text === "sizeBasedVideoSchema").getText(source), ctx);
  const result = ctx.sizeBasedVideoSchema({ properties: { size: { type: "string", enum: ["720x1280"], title: "竖屏尺寸", default: "720x1280", "x-widget": "select", "x-icon": "custom" } } }, { video: { upload_profile: "veo_reference" } }, {});
  assert.deepEqual(Array.from(result.properties.size.enum), ["720x1280"]);
  assert.equal(result.properties.size.title, "竖屏尺寸");
  assert.equal(result.properties.size["x-widget"], "select");
});

test("image schema fields remain editable and the same explicit size reaches quotes and submission", () => {
  const source = sourceFile("ModelWorkspace.tsx");
  const ctx = { isImage: true, useMemo: fn => fn(), schemaProperties: schema => schema.properties || {}, workbenchInputSchema: { properties: { count: { enum: [1, 3] }, aspect_ratio: { enum: ["9:16"] }, image_size: { enum: ["2K"] }, size: { enum: ["800x1200"] }, quality: { enum: ["high"] } } }, model: { runtime_rule: {} } };
  const config = findNode(source, n => ts.isVariableDeclaration(n) && n.name.getText(source) === "imageOptionSchema");
  execute(`var ${config.getText(source)};`, ctx);
  assert.deepEqual(Object.keys(ctx.imageOptionSchema.properties), ["count", "aspect_ratio", "image_size", "size", "quality"]);
  Object.assign(ctx, { imageProperties: ctx.imageOptionSchema.properties, params: { count: 3, aspect_ratio: "9:16", image_size: "2K", size: "800x1200" }, fallbackImageCount: 1, fallbackImageRatio: "1:1", fallbackImageSize: "1K" });
  for (const name of ["imageCount", "imageRatio", "imageSize"]) execute(`var ${findNode(source, n => ts.isVariableDeclaration(n) && n.name.getText(source) === name).getText(source)};`, ctx);
  assert.deepEqual([ctx.imageCount, ctx.imageRatio, ctx.imageSize], [3, "9:16", "2K"]);
  // Execute the actual image parameter expression used by submission.
  const imageParams = findNode(source, n => ts.isVariableDeclaration(n) && n.name.getText(source) === "imageParams");
  Object.assign(ctx, { buildImageGenerationParams: ({ count, ratio, imageSize }) => ({ count, n: count, aspect_ratio: ratio, image_size: imageSize, size: "derived" }), isAliyunQwenImage: false, buildLanguageParams: () => ({}), selectedLanguage: {}, prompt: "test", bottom: {} });
  execute(`var ${imageParams.getText(source)};`, ctx);
  assert.equal(ctx.imageParams.size, "800x1200");
  assert.equal(ctx.imageParams.count, 3);
  const estimate = findNode(source, n => ts.isVariableDeclaration(n) && n.name.getText(source) === "estimateBody");
  Object.assign(ctx, { isVideo: false, isAudio: false, isMultiCollab: false, refImages: [], referenceAssetIds: [] });
  execute(`var estimateBody = (${estimate.initializer.arguments[0].getText(source)})();`, ctx);
  assert.equal(JSON.parse(ctx.estimateBody).params.size, "800x1200");
  assert.equal(JSON.parse(ctx.estimateBody).params.count, 3);
});

test("history opens from the same dropdown as photo and novel and keeps the model intro", () => {
  const source = sourceFile("ModelWorkspace.tsx");
  const text = source.getFullText();
  const panel = text.slice(text.indexOf("data-starai-history"), text.indexOf("{messages.length === 0"));
  assert.match(panel, /historyOpen && \(/);
  assert.match(panel, /sm:absolute sm:left-0/);
  assert.match(panel, /loadTaskHistory\(item\.id\)/);
  assert.match(panel, /loadConversation\(item\.id\)/);
  assert.equal(text.includes("inset-y-0 left-0"), false);
  assert.doesNotMatch(text, /\{!historyOpen && \([\s\S]{0,240}modelDescription/);
});
