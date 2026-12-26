using System;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Collections.Generic;
using System.Text;
using System.Text.RegularExpressions;
using System.Globalization;
using System.Drawing;
using System.Drawing.Imaging;

class Evidence {
    public string Folder;
    readonly string app,debug,root;
    Dictionary<string,string> zh=new Dictionary<string,string>();
    string OptionText(TaskRecord f){
        return Regex.Replace(Regex.Replace(f.Options,@"[^\w.，、（）「」 +\-]",""),@"(?:WL|VF)[A-Za-z0-9_]+",m=>{
            string name;return zh.TryGetValue("global.region."+m.Value.Substring(2),out name)?Token(name):m.Value;
        });
    }
    readonly DateTime since;
    string version="版本待核对",zipName;
    readonly List<string> warnings=new List<string>();
    public Evidence(string appDir,string rootDir,DateTime start){
        app=appDir;root=Program.SafeRoot(rootDir,app);
        since=start.AddSeconds(-2);debug=Path.Combine(app,"debug");
        try{
            var v=Regex.Match(File.ReadAllText(Path.Combine(app,"interface.json")),"\"version\"\\s*:\\s*\"([v0-9][a-z0-9.\\-+]+)\"",RegexOptions.IgnoreCase);
            if(v.Success)version=v.Groups[1].Value;
            zh=Host.Parse<Dictionary<string,string>>(File.ReadAllText(Path.Combine(app,"locales","interface","zh_cn.json")))??zh;
        }catch{}
    }
    public void EnsureFolder(){
        if(Folder!=null)return;
        string path=Path.Combine(root,"Issue-"+since.AddSeconds(2).ToString("yyyyMMdd-HHmmss")+"-"+Guid.NewGuid().ToString("N").Substring(0,6));
        if(Directory.Exists(path))throw new IOException("本轮目录冲突");
        Directory.CreateDirectory(path);Folder=path;
        File.WriteAllText(Path.Combine(path,"提交前检查.txt"),"本目录仅本地保存。先检查截图、昵称、UID、账号与日志内容。只上传核对过的文件。context 仅供本地定位，不要直接上传整个目录。"+Environment.NewLine,Encoding.UTF8);
    }
    void Warn(string msg){
        warnings.Add(msg);Program.Note(msg);
    }
    public void TryScreens(Screens cam,TaskRecord f,bool after){
        try{cam.Dump(f,Folder,after);}catch(Exception ex){Warn(f.Prefix+" 软件截图 "+ex.Message);}
    }
    static DateTime TimeOf(string name){
        DateTime t;
        string s=Path.GetFileName(name);
        int dot=s.IndexOf('_');
        if(dot<19||!DateTime.TryParseExact(s.Substring(0,19),"yyyy.MM.dd-HH.mm.ss",CultureInfo.InvariantCulture,DateTimeStyles.None,out t))return DateTime.MinValue;
        int ms;if(dot>20&&Int32.TryParse(s.Substring(20,dot-20),out ms)&&ms>=0&&ms<1000)t=t.AddMilliseconds(ms);
        return t;
    }
    public void Vision(TaskRecord f){
        try{
            string v=Path.Combine(debug,"vision");
            if(!Directory.Exists(v))return;
            string dir=Path.Combine(Folder,"context",f.Prefix);
            long used=0;
            foreach(var file in new DirectoryInfo(v).EnumerateFiles().Where(x=>Regex.IsMatch(x.Extension,@"^\.(jpg|png|jpeg)$",RegexOptions.IgnoreCase))
                .Where(x=>TimeOf(x.Name)>=since&&TimeOf(x.Name)>=f.Seen.AddSeconds(-6)&&TimeOf(x.Name)<=f.Seen)
                .OrderByDescending(x=>TimeOf(x.Name)).Take(12)){
                if((file.Attributes&FileAttributes.ReparsePoint)!=0||file.Length<=0||used+file.Length>12582912)continue;
                Directory.CreateDirectory(dir);file.CopyTo(Path.Combine(dir,file.Name));used+=file.Length;
            }
        }catch(Exception e){Warn(f.Prefix+" vision "+e.Message);}
    }
    static readonly Regex uid=new Regex(@"\bUID\s*[:：]?\s*\d{5,}",RegexOptions.IgnoreCase|RegexOptions.Compiled);
    static readonly Regex digits=new Regex(@"(?<!\d)\d{10,}(?!\d)",RegexOptions.Compiled);
    static readonly string[] sensitive={"cookie","authorization","bearer ","password","access_token","refresh_token","api_key","api-key","apikey","clipboard","http://","https://",":\\users\\",":/users/"};
    static readonly Regex ipc=new Regex(@"ipc://[^\]\s""]+",RegexOptions.Compiled);
    static readonly Regex uuid=new Regex(@"\b[0-9a-fA-F]{8}-(?:[0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}\b|""(?:uuid|hwnd)"":""[^""]*""",RegexOptions.Compiled);
    string Clean(string line){
        string lower=line.ToLowerInvariant();
        foreach(string k in sensitive)if(lower.Contains(k))return "[sensitive line removed]";
        if(line.IndexOf(":/",StringComparison.Ordinal)>=0||line.IndexOf(":\\",StringComparison.Ordinal)>=0)
            line=ipc.Replace(line.Replace(app.Replace('\\','/'),"<MaaEnd>").Replace(app.Replace("\\","\\\\"),"<MaaEnd>").Replace(app,"<MaaEnd>"),"ipc://local");
        if(lower.Contains("uid"))line=uid.Replace(line,"UID [hidden]");
        if(lower.Contains("\"text\"")||lower.Contains("ocr"))line=digits.Replace(line,"[hidden]");
        if(line.Contains("uuid")||line.Contains("hwnd")||line.Contains("event_id="))line=uuid.Replace(line,"[hidden]");
        return line;
    }
    static FileStream ReadShared(string path){return new FileStream(path,FileMode.Open,FileAccess.Read,FileShare.ReadWrite|FileShare.Delete,131072,FileOptions.SequentialScan);}
    static DateTime Rotation(string path){
        string name=Path.GetFileName(path);
        if(name=="maafw.log")return DateTime.MaxValue;
        DateTime t;
        if(name.Length>29&&DateTime.TryParseExact(name.Substring(10,19),"yyyy.MM.dd-HH.mm.ss",CultureInfo.InvariantCulture,DateTimeStyles.None,out t))return t.AddSeconds(1);
        return DateTime.MinValue;
    }
    static DateTime Stamp(string s){
        DateTime t;
        if(s.Length>=25&&DateTime.TryParseExact(s.Substring(1,23),"yyyy-MM-dd HH:mm:ss.fff",CultureInfo.InvariantCulture,DateTimeStyles.None,out t))return t;
        return DateTime.MinValue;
    }
    static readonly Regex taskId=new Regex(@"""task_id"":(\d+)",RegexOptions.Compiled);
    static readonly Regex result=new Regex(@"""reason"":""([A-Za-z_]+)""",RegexOptions.Compiled);
    static readonly Regex endNode=new Regex(@"_([A-Za-z0-9_.@-]+)\.png$",RegexOptions.Compiled);
    static string Token(string s){return Regex.Replace(s??"", @"[^A-Za-z0-9_.\u3400-\u9fff +-]","");}
    void Game(TaskRecord f,string name){
        if(Path.GetFileName(name)!=name||!Regex.IsMatch(name,@"^[0-9.\-]+_[a-zA-Z0-9_.@\-]+\.png$"))return;
        var time=TimeOf(name);
        if(time<f.Start.AddSeconds(-1)||time>f.End.AddSeconds(1))return;
        string file=Path.Combine(debug,"on_error",name);
        if(!File.Exists(file)||(File.GetAttributes(file)&FileAttributes.ReparsePoint)!=0)return;
        using(var stream=ReadShared(file))
        using(var b=new Bitmap(stream)){
            using(var g=Graphics.FromImage(b)){
                // Mask the HUD footer, where the account UID is displayed.
                g.FillRectangle(Brushes.Black,b.Width*5/100,b.Height*96/100,b.Width/4,b.Height-b.Height*96/100);
            }
            string save=f.Prefix+"-Game.png";
            Screens.Save(b,Path.Combine(Folder,save));f.Game=save;
        }
    }
    void Extract(ZipArchive zip,List<TaskRecord> failed,List<TaskRecord> successes){
        var sources=Directory.EnumerateFiles(debug,"maafw*.log*").Where(p=>Regex.IsMatch(Path.GetFileName(p),@"^maafw(?:\.bak\.[0-9.\-]+)?\.log(?:\.gz)?$")&&Rotation(p)>since)
            .OrderBy(Rotation).ThenBy(p=>p).ToArray();
        var wanted=failed.Concat(successes).Where(f=>f.Number>0).ToDictionary(f=>f.Number);
        TaskRecord current=null;StreamWriter writer=null;
        string shot=null;
        try{
            foreach(var file in sources){
                if(wanted.Count==0)break;
                using(var raw=ReadShared(file))
                using(var input=new StreamReader(file.EndsWith(".gz")?(Stream)new GZipStream(raw,CompressionMode.Decompress):raw,Encoding.UTF8,true,131072)){
                    string line;
                    while((line=input.ReadLine())!=null){
                        bool isTask=line.Contains("Tasker::run_task] task ");
                        if(isTask){
                            long n;TaskRecord f;DateTime t=Stamp(line);
                            if(t>=since&&long.TryParse(taskId.Match(line).Groups[1].Value,out n)&&wanted.TryGetValue(n,out f)&&t<=f.Seen.AddSeconds(3)){
                                if(line.Contains("task start:")&&current!=f){
                                    // A missed end must not swallow the next queued task.
                                    if(writer!=null){writer.Dispose();writer=null;}
                                    current=null;
                                    if(f.Name=="AutoEssence"&&!line.Contains(@"""entry"":""AutoEssence"))continue;
                                    current=f;f.Start=t;shot=null;
                                    if(failed.Contains(f))writer=new StreamWriter(zip.CreateEntry("task-"+f.Prefix+"-maafw.log",CompressionLevel.Optimal).Open(),new UTF8Encoding(false),65536);
                                }else if(current==f&&line.Contains("task end:")){
                                    bool include=writer!=null;
                                    if(include){writer.WriteLine(Clean(line));writer.Dispose();writer=null;}
                                    f.End=t;f.Reason=result.Match(line).Groups[1].Value;
                                    f.Counts.Verified=true;
                                    if(include)f.Log="task-"+f.Prefix+"-maafw.log";
                                    wanted.Remove(n);current=null;
                                    if(include&&shot!=null){
                                        f.Node=endNode.Match(shot).Groups[1].Value;
                                        try{Game(f,shot);}catch(Exception ex){Warn(f.Prefix+" 游戏图 "+ex.Message);}
                                    }
                                    if(wanted.Count==0)break;
                                    continue;
                                }
                            }
                        }
                        if(current==null)continue;
                        if(current.Name=="AutoEssence"&&line.Contains("PipelineTask node done"))current.Counts.Observe(line,current.Number);
                        if(writer==null)continue;
                        if(line.Contains("save on error to ")&&line.TrimEnd().EndsWith(".png"))shot=Path.GetFileName(line.TrimEnd());
                        writer.WriteLine(Clean(line));
                    }
                }
            }
        }finally{if(writer!=null)writer.Dispose();}
        foreach(var f in wanted.Values)Warn(f.Prefix+" 未找到完整的同轮起止记录");
    }
    void WriteZip(List<TaskRecord> fails,List<TaskRecord> successes){
        string name="MaaEnd-logs-"+Token(version)+"-"+since.AddSeconds(2).ToString("yyyyMMdd-HHmmss")+"-failed.zip";
        string temp=Path.Combine(Folder,name+".partial");
        using(var stream=new FileStream(temp,FileMode.CreateNew,FileAccess.Write))
        using(var zip=new ZipArchive(stream,ZipArchiveMode.Create)){
            Extract(zip,fails,successes);
            using(var w=new StreamWriter(zip.CreateEntry("README.txt").Open(),Encoding.UTF8)){
                w.WriteLine("MaaEnd "+version+" / Reporter "+Program.Version+" / "+since.ToString("zzz"));
                w.WriteLine("从本机 debug 下的实时和轮转日志按框架任务 ID 提取，已尝试脱敏。请在分享前复核。");
                foreach(var f in fails){
                    w.WriteLine("{0} {1} {2} {3} {4} {5} {6}",f.Prefix,Token(f.Name),f.Log??"日志不完整",f.Start,f.End,f.Reason,f.Node);
                    if(f.Name=="AutoEssence")w.WriteLine(f.Counts.Summary());
                }
            }
        }
        if(fails.Any(f=>f.Log!=null)){File.Move(temp,Path.Combine(Folder,name));zipName=name;}
        else File.Delete(temp);
    }
    static string Label(TaskRecord f){
        return (f.Name=="AutoEssence"?"基质刷取":f.Name=="GiftOperator"?"赠送干员礼物":f.Name=="ResourceRecycleStation"?"资源回收站":Token(f.Name))+(f.Number>0?"（"+f.Number+"）":"（未分配运行 ID）");
    }
    public void Draft(List<TaskRecord> fails){
        var b=new StringBuilder();
        b.AppendLine("### 客户端类型\n\nMXU（Windows / macOS / Linux）\n");
        b.AppendLine("### 问题描述及复现步骤\n");
        b.AppendLine("在 Windows 上使用 MaaEnd "+version+"，于 "+since.AddSeconds(2).ToString("yyyy-MM-dd HH:mm:ss zzz")+" 开始监控任务列表。以下为同一轮中观察到的失败。\n");
        foreach(var f in fails){
            b.AppendLine("**第 "+f.Position+" 项 · "+Label(f)+"**\n");
            b.AppendLine(String.IsNullOrEmpty(f.Options)?"运行该任务。":OptionText(f)+"，运行该任务。");
            if(f.Name=="AutoEssence")b.AppendLine(f.Counts.Summary().Replace("计数异常。","**计数异常**。"));
            string phase=f.End==DateTime.MinValue?"检测到失败，仍需核对框架日志":("结束，框架返回 "+Token(f.Reason));
            b.AppendLine("\n"+(f.End==DateTime.MinValue?f.Seen:f.End).ToString("yyyy-MM-dd HH:mm:ss")+" "+phase+"。"+(String.IsNullOrEmpty(f.Node)?"":"错误截图对应节点为 "+Token(f.Node)+"。")+"\n");
            if(f.Node=="AutoEssenceClickEssenceStartButton"&&f.Reason=="recognition_timeout")
                b.AppendLine("程序发出开启挑战操作后，未在时限内识别到预期的后续界面。\n");
            if(f.Node=="GiftOperatorMoveFail")
                b.AppendLine("呼唤干员后，程序尝试调整角色朝向，未找到可交互的对话入口。\n");
            if(f.Node=="AutoEssenceClickDiscardButton"&&f.Reason=="action_failed")
                b.AppendLine("最后一次放弃奖励操作未等到预期界面，请核对是否已返回可激发状态。\n");
        }
        b.AppendLine("预期各项按配置完成。复现频率及触发条件尚未确认。\n\n### 日志文件\n");
        b.AppendLine(zipName==null?"尚无完整任务日志包，请先核对原生导出。":"["+zipName+"](./"+zipName+") 为本轮失败任务日志摘录。");
        b.AppendLine("\n### 软件画面截图\n");
        if(File.Exists(Path.Combine(Folder,"MaaEnd-debug.png")))b.AppendLine("![开始时的调试页](./MaaEnd-debug.png)\n");
        foreach(var f in fails)b.AppendLine(f.Software==null?Label(f)+" 未取得失败附近的有效窗口画面。\n":"!["+Label(f)+" 失败附近的 MaaEnd 窗口](./"+f.Software+")\n");
        b.AppendLine("### 游戏画面截图\n");
        foreach(var f in fails)b.AppendLine(f.Game==null?Label(f)+" 未找到可核实的游戏失败截图。\n":"!["+Label(f)+" 游戏画面](./"+f.Game+")\n");
        string dst=Path.Combine(Folder,"Issue.md");
        string tmp=dst+".tmp";File.WriteAllText(tmp,b.ToString(),new UTF8Encoding(false));
        if(File.Exists(dst))File.Replace(tmp,dst,null);else File.Move(tmp,dst);
    }
    void WriteCounts(List<TaskRecord> fails,List<TaskRecord> successes){
        var rows=fails.Concat(successes).Where(f=>f.Name=="AutoEssence").OrderBy(f=>f.Position).ToList();
        if(rows.Count==0)return;
        int alerts=rows.Count(f=>f.Counts.Mismatch);
        if(Folder==null&&alerts==0)return;
        var lines=new List<string>{
            "基质刷取核对  "+since.AddSeconds(2).ToString("yyyy-MM-dd HH:mm:ss zzz"),
            String.Format("共 {0} 项，计数异常 {1} 项，日志不完整 {2} 项。",rows.Count,alerts,rows.Count(f=>!f.Counts.Verified)),
            "根据框架节点统计，无法验证实际掉落。计数异常不改变 MXU 状态。"
        };
        foreach(var f in rows){
            lines.Add("");
            lines.Add((f.Counts.Mismatch?"【计数异常】":"")+"第 "+f.Position+" 项（"+f.Number+"）  MXU "+(fails.Contains(f)?"失败":"成功")+"  "+OptionText(f));
            lines.Add(f.Counts.Summary());
        }
        Directory.CreateDirectory(Folder??root);
        string file=Folder==null?"MaaEnd_基质计数异常_"+since.AddSeconds(2).ToString("yyyyMMdd_HHmmss")+"_"+Guid.NewGuid().ToString("N").Substring(0,6)+".txt":"基质刷取核对.txt";
        string path=Path.Combine(Folder??root,file);
        File.WriteAllLines(path,lines,Encoding.UTF8);
        if(alerts>0)Program.Note("基质计数异常 "+alerts+" 项，详见 "+path);
    }
    public void Finish(List<TaskRecord> fails,List<TaskRecord> successes=null){
        successes=successes??new List<TaskRecord>();
        try{
            if(fails.Count>0)WriteZip(fails,successes);
            else if(successes.Count>0)Extract(null,fails,successes);
        }catch(Exception ex){Warn("日志提取失败 "+ex.Message);}
        try{WriteCounts(fails,successes);}catch(Exception ex){Warn("基质计数写入失败 "+ex.Message);}
        if(fails.Count==0)return;
        Draft(fails);
        var notes=new List<string>{"Issue.md 是草稿，GitHub 附件上传后需替换相对路径。游戏图仅遮挡常见 UID 区域。","软件截图按检测时间前后保存，优先引用失败后的第一帧。核对实际时间、版本及截图再提交。"};
        foreach(var f in fails.Concat(successes).Where(x=>x.Name=="AutoEssence"&&x.Counts.Mismatch))notes.Add(f.Prefix+" "+f.Counts.Summary());
        foreach(var f in fails)notes.Add(f.Prefix+" "+f.Seen.ToString("O")+" "+f.Id+" "+(f.Software??f.Missing??"缺少软件截图")+" "+(f.Game??"缺少游戏图"));
        notes.AddRange(warnings);
        File.AppendAllLines(Path.Combine(Folder,"提交前检查.txt"),notes,Encoding.UTF8);
    }
}