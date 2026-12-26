"use strict";

async function websiteFiles(container, { id, fileAPI, watch, jump, line, between, field, check, hint, button, form, link }) {
  const [, , , mode = "folder", path = "."] = route;
  const parent = name => name.includes("/") ? name.slice(0,name.lastIndexOf("/")) : ".";
  const dir = mode === "edit" ? parent(path) : path;
  const target = name => dir === "." ? name : dir + "/" + name;
  const folder = name => jump(id,"Files","folder",name);
  const back = () => folder(dir);
  function transfer(name,body,overwrite,meter) {
    return new Promise((resolve,reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("POST","/api/"+fileAPI("upload",name,overwrite));
      xhr.setRequestHeader("X-Requested-With","maxpanel");
      if (meter) xhr.upload.onprogress = e => {
        if (e.lengthComputable) meter.value = e.loaded / e.total;
      };
      xhr.onerror = xhr.onabort = () => reject(new Error("Connection interrupted. Refresh the folder to check this file."));
      xhr.onload = () => {
        if (xhr.status === 401) { location.reload(); return reject(new Error("Session expired")); }
        if (xhr.status >= 200 && xhr.status < 300) return resolve();
        let error;
        try { error = JSON.parse(xhr.responseText).error; } catch {}
        reject(new Error(error || "Upload failed"));
      };
      xhr.send(body);
    });
  }
  function filename(value) {
    if (!value || [".",".."].includes(value) || /[\\/]/.test(value)) throw new Error("Choose a name without slashes.");
    return target(value);
  }
  async function edit(path) {
    const editBox = node("textarea");
    editBox.id="editor";editBox.spellcheck=false;
    const label = node("label","Text content");
    label.append(editBox);
    if (path) editBox.value=(await api(fileAPI("read",path))).text;
    if (!container.isConnected) return;
    const initial = editBox.value;
    const save=form("Save file",async data=>{
      const blob=new Blob([editBox.value]);
      if (blob.size>256*1024) throw new Error("The editor supports files up to 256 KiB.");
      await transfer(path||filename(data.name),blob,!!path);
      if (!container.isConnected) return;
      watch(null);
      toast("File saved");
      back();
    },...(path?[]:[field("Filename","name")]),label);
    watch(() => editBox.value !== initial || !!save.elements.name?.value);
    container.replaceChildren(between(node("h2",path||"New text file"),button("Cancel",back)),hint("Edit text files up to 256 KiB. Save before leaving this page."),save);
    (path ? editBox : save.elements.name).focus();
  }
  if (mode === "edit" || mode === "new") return edit(mode === "edit" ? path : "");
  const entries = group("rows");
  const picker = field("Select files or a ZIP","upload","","file");
  const input = picker.querySelector("input");
  input.multiple = true;
  const results = group("form-group");
  results.setAttribute("role","status");
  const uploader = form("Upload files",async data => {
    const files = [...input.files];
    results.replaceChildren();
    let failed = 0;
    for (const file of files) {
      if (!container.isConnected) return;
      const meter = node("progress");
      meter.setAttribute("aria-label",file.name);
      const status = node("span","Uploading…");
      results.append(group("",between(node("code",file.name),status),meter));
      try {
        if (file.size > 64*1024*1024) throw new Error("Larger than 64 MiB. Use SSH for this file.");
        await transfer(filename(file.name),file,!!data.replace,meter);
        meter.value = 1;
        status.textContent = "Uploaded";
        status.className = "good";
      } catch (err) {
        status.textContent = err.message;
        status.className = "bad";
        meter.remove();
        failed++;
      }
    }
    if (!container.isConnected) return;
    uploader.reset();
    if (failed) results.prepend(hint((files.length-failed) + " of " + files.length + " uploaded. Select only the failed files to try again."));
    else toast("Upload complete");
    await browse();
  },picker,hint("Up to 64 MiB each. To extract a ZIP, stay under 32 MiB compressed and 192 MiB expanded."),
    check("replace","Replace matching files","Leave off to keep existing files."));
  const mkdir = form("Create folder",async data=>{
    await api(fileAPI("mkdir",filename(data.name)),"POST");
    mkdir.reset();
    await browse();
  },field("Folder name","name"));
  const tools = node("details");
  tools.open = mode === "upload";
  tools.append(node("summary","Upload files or create a folder"),group("pair",uploader,mkdir),results);
  const bar = line(button("New file",()=>jump(id,"Files","new",dir)),button("Refresh",browse));
  const crumbs = line(button("Root",()=>folder(".")));
  if (dir !== ".") {
    const parts = dir.split("/");
    parts.forEach((name,i)=>crumbs.append("/",button(name,()=>folder(parts.slice(0,i+1).join("/")))));
    bar.prepend(button("Up one folder",()=>folder(parent(dir))));
  }
  container.replaceChildren(between(crumbs,bar),tools,entries);
  async function browse() {
    if (!container.isConnected) return;
    entries.textContent="Reading folder…";
    const data = await api(fileAPI("list",dir));
    entries.replaceChildren();
    data.items.sort((a,b)=>Number(b.directory)-Number(a.directory)||a.name.localeCompare(b.name));
    for(const item of data.items) {
      const path=target(item.name);
      const controls=line();
      if(item.directory) controls.append(button("Open",()=>folder(path)));
      else {
        if(item.size<=256*1024)controls.append(button("Edit",()=>jump(id,"Files","edit",path)));
        controls.append(link("Download","/api/"+fileAPI("download",path),true));
        if(item.name.toLowerCase().endsWith(".zip"))controls.append(button("Extract",async()=>{
          if(await promptAction("Extract "+item.name+"?", "This writes files in this folder and replaces matching files. Back up first. A failed extraction can leave partial changes. Limits are 32 MiB compressed and 192 MiB expanded.", "Extract and replace")){
            await api(fileAPI("extract",path,true),"POST");await browse();
          }
        }));
      }
      controls.append(button("Delete",async()=>{
        if(await promptAction("Delete "+item.name+"?", "This permanently removes the file or empty folder.","Delete")){
          await api(fileAPI("remove",path),"POST");await browse();
        }
      },"danger"));
      const name = node("code",item.name);
      if (item.directory) name.prepend(icon("folder"));
      entries.append(between(group("unit",name,hint(item.directory?"Folder":bytes(item.size))),controls));
    }
    if(!data.items.length)entries.append(hint("This folder is empty. Upload a file to get started."));
    if(data.limited)entries.append(hint("Showing the first 2,000 directory entries."));
  }
  await browse();
}
