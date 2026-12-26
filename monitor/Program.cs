using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Net;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;
using System.Reflection;
[assembly:AssemblyVersion("0.6.0.0")]
[assembly:AssemblyInformationalVersion("0.6.0")]
[assembly:AssemblyTitle("MaaEnd Failure Reporter")]

partial class Host {
    public int Port,Pid;
    public string Root,Key;
    [DllImport("iphlpapi.dll")] static extern int GetExtendedTcpTable(byte[] bytes,ref int length,bool order,int family,int table,int reserved);
    [DllImport("user32.dll")] static extern IntPtr FindWindowEx(IntPtr parent,IntPtr last,string name,string title);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr w,StringBuilder text,int size);
    public IntPtr Window(){
        IntPtr found=IntPtr.Zero,h=IntPtr.Zero;
        while((h=FindWindowEx(IntPtr.Zero,h,null,null))!=IntPtr.Zero){
            int p;WindowCamera.GetWindowThreadProcessId(h,out p);
            if(p!=Pid||!WindowCamera.IsWindowVisible(h))continue;
            var s=new StringBuilder(512);GetWindowText(h,s,512);
            string title=s.ToString().ToLowerInvariant();
            if(!title.Contains("maaend")&&!title.Contains("mxu"))continue;
            if(found!=IntPtr.Zero)return IntPtr.Zero;
            found=h;
        }
        return found;
    }
    static IEnumerable<Tuple<int,int>> Listeners(){
#if TEST
        string sim=Environment.GetEnvironmentVariable("REPORTER_TEST_LISTENER");
        if(!String.IsNullOrEmpty(sim)){
            var kv=sim.Split(':');yield return Tuple.Create(Int32.Parse(kv[0]),Int32.Parse(kv[1]));yield break;
        }
#endif
        int n=16384;
        for(int i=0;i<4&&n<=16777216;i++){
            byte[] a=new byte[n];int code=GetExtendedTcpTable(a,ref n,false,2,3,0);
            if(code==122)continue;
            if(code!=0)throw new IOException("TCP table "+code);
            int count=BitConverter.ToInt32(a,0);
            for(int k=0;k<count;k++){
                int j=4+24*k;
                int ip=BitConverter.ToInt32(a,j+4);
                if((ip==0||ip==0x0100007f)&&BitConverter.ToInt32(a,j)==2)
                    yield return Tuple.Create(a[j+8]*256+a[j+9],BitConverter.ToInt32(a,j+20));
            }
            yield break;
        }
        throw new IOException("无法读取监听端口");
    }
    public static Host Resolve(int port){
        var all=Listeners().ToList();
        var hits=new List<Host>();
        var problems=new List<string>();
        foreach(var pair in all){
            int p=pair.Item1;
            if(port==0?(p<12701||p>12710):p!=port)continue;
            if(all.Count(x=>x.Item1==p)!=1)continue;
            try{
                var h=Identify(pair.Item2,p);
                if(h!=null)hits.Add(h);
            }catch(System.ComponentModel.Win32Exception e){problems.Add(e.Message);}
        }
        if(hits.Count!=1)throw new IOException("无法唯一确定 MaaEnd 监听进程，请检查 Web 服务及 --port。"+String.Join(" | ",problems));
        return hits[0];
    }
    public static bool Ambiguous(){
        return new[]{"MaaEnd","MXU","mxu-tauri"}.Sum(x=>Process.GetProcessesByName(x).Length)>1;
    }
    public bool Alive(){return Current()&&Listeners().Where(t=>t.Item1==Port).Select(t=>t.Item2).SequenceEqual(new[]{Pid});}
    public T Fetch<T>(string path){
        if(!Alive())throw new IOException("端口所属进程变化");
        var req=(HttpWebRequest)WebRequest.Create("http://127.0.0.1:"+Port+"/api/"+path);
        req.Proxy=null;req.AllowAutoRedirect=false;req.Timeout=2100;req.ReadWriteTimeout=2100;req.KeepAlive=true;
        using(var r=(HttpWebResponse)req.GetResponse())
        using(var stream=r.GetResponseStream())
        using(var raw=new MemoryStream()){
            if(r.StatusCode!=HttpStatusCode.OK)throw new IOException("MXU HTTP "+(int)r.StatusCode);
            int size;byte[] b=new byte[16384];
            while((size=stream.Read(b,0,b.Length))>0){
                raw.Write(b,0,size);
                if(raw.Length>16777216)throw new IOException("MXU response too large");
            }
            return Parse<T>(Encoding.UTF8.GetString(raw.ToArray()));
        }
    }
    public static T Parse<T>(string json){return new JavaScriptSerializer{MaxJsonLength=16777216}.Deserialize<T>(json);}
}
class Config {public List<ListInfo> instances{get;set;}}
class ListInfo {public string id{get;set;} public string name{get;set;} public List<Job> tasks{get;set;}}
class Job {public string id{get;set;} public string taskName{get;set;} public Dictionary<string,Option> optionValues{get;set;}}
class Option {public string caseName{get;set;} public string[] caseNames{get;set;} public object value{get;set;} public Dictionary<string,object> values{get;set;}}
class State {public Dictionary<string,Live> instances{get;set;}}
class Live {public bool? is_running{get;set;} public Run task_run_state{get;set;}}
class Run {public Dictionary<string,string> statuses{get;set;} public Dictionary<string,string> mappings{get;set;} public long[] pending_task_ids{get;set;}}

class Program {
    public const string Version="0.6.0";
    public static string Here=AppDomain.CurrentDomain.BaseDirectory;
    static string[] args;
    static bool Has(string k){return args.Contains(k);}
    static string Val(string k,string fallback){
        for(int i=0;i<args.Length;i++){
            if(args[i]==k&&i+1<args.Length)return args[i+1];
            if(args[i].StartsWith(k+"=",StringComparison.Ordinal))return args[i].Substring(k.Length+1);
        }
        return fallback;
    }
    internal static string Describe(Exception e){
        var cause=e.GetBaseException();
        return cause.GetType().Name+" 0x"+cause.HResult.ToString("X8")+" "+cause.Message;
    }
    public static void Note(string text){
        try{lock(Here)File.AppendAllText(Path.Combine(Here,"Watch.log"),DateTime.Now.ToString("s")+" "+text+Environment.NewLine,Encoding.UTF8);}catch{}
    }
    static string Quote(string s){
        var b=new StringBuilder("\"");int slashes=0;
        foreach(char c in s){
            if(c=='\\'){slashes++;continue;}
            b.Append('\\',c=='"'?2*slashes+1:slashes);slashes=0;b.Append(c);
        }
        return b.Append('\\',slashes*2).Append('"').ToString();
    }
    internal static Process Start(string exe,IEnumerable<string> a){
        return Process.Start(new ProcessStartInfo(Path.Combine(Here,exe),String.Join(" ",a.Select(Quote))){
            UseShellExecute=false,CreateNoWindow=true,WorkingDirectory=Here,RedirectStandardOutput=false,RedirectStandardError=false});
    }
    static int Core(Host h,bool prepare){
        var flags=new List<string>();
        for(int i=0;i<args.Length;i++){
            string a=args[i];
            if(a=="--watch")continue;
            if(a=="--issue-root"||(prepare&&a=="--instance")){i++;continue;}
            if(a.StartsWith("--issue-root=")||(prepare&&a.StartsWith("--instance=")))continue;
            flags.Add(a);
        }
        if(h!=null&&Val("--port",null)==null){flags.Add("--port");flags.Add(h.Port.ToString());}
        using(var p=Start("ReporterCore.exe",flags)){p.WaitForExit();return p.ExitCode;}
    }
    internal static void Finish(string key){
        EventWaitHandle end,done;
        if(!EventWaitHandle.TryOpenExisting(key+"end",out end))return;
        using(end){
            if(!EventWaitHandle.TryOpenExisting(key+"done",out done))return;
            using(done){end.Set();if(!done.WaitOne(600000))Note("等待材料生成超过 10 分钟，将继续原生导出");}
        }
    }
    internal static string SafeRoot(string path,string app){
        if(!Path.IsPathRooted(path)||path.StartsWith(@"\\")||path.Length<3||path[1]!=':'||!(path[2]=='\\'||path[2]=='/'))throw new ArgumentException("需指定本地绝对路径");
        string dir=Path.GetFullPath(path).TrimEnd('\\')+"\\";
        if(dir.StartsWith(Path.GetFullPath(app).TrimEnd('\\')+"\\",StringComparison.OrdinalIgnoreCase))throw new ArgumentException("禁止将材料写入 MaaEnd 安装目录");
        return dir;
    }
    // Native launch with no inherited handles: MXU must not wait for the watcher's
    // inherited stdout or stderr pipe when the short-lived first task returns.
    [StructLayout(LayoutKind.Sequential)] struct Startup {
        public int cb;
        public IntPtr reserved,desktop,title;
        public int x,y,w,h,charsX,charsY,fill,flags;
        public short show,reservedSize;
        public IntPtr reservedPtr,input,output,error;
    }
    [StructLayout(LayoutKind.Sequential)] struct ProcInfo {
        public IntPtr process,thread;public int pid,tid;
    }
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)]
    static extern bool CreateProcess(string exe,StringBuilder line,IntPtr ap,IntPtr at,bool inherit,uint flags,IntPtr env,string cwd,ref Startup si,out ProcInfo pi);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);
    internal static void Spawn(string dir,Host h,string selector){
        var exe=Path.Combine(Here,"MaaEndFailureReporter.exe");
        var argv=new[]{exe,"--watch-child","--owner",h.Key,"--instance",selector,"--issue-root",dir,"--port",h.Port.ToString()};
        var si=new Startup{cb=Marshal.SizeOf(typeof(Startup))};ProcInfo pi;
        if(!CreateProcess(exe,new StringBuilder(String.Join(" ",argv.Select(Quote))),IntPtr.Zero,IntPtr.Zero,false,0x08000000,IntPtr.Zero,Here,ref si,out pi))
            throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error());
        CloseHandle(pi.thread);CloseHandle(pi.process);
    }
    static int Run(){
        bool watch=Has("--watch"),child=Has("--watch-child");
        if(Has("--version")){Console.WriteLine(Version);return 0;}
        if(watch&&(!Has("--prepare-debug")||Has("--export-logs")||Has("--after-run")||Has("--check")||Has("--defer-on-stall"))){Note("--watch 仅配合 --prepare-debug 使用");return 2;}
        bool final=Has("--export-logs")&&!Has("--after-run")&&!Has("--defer-on-stall")&&!Has("--check")&&!Has("--prepare-debug");
        Host h=null;
        string selector=Val("--instance","日常"),key=null;
        try{
            int port=int.Parse(Val("--port","0"));
            if(port<0||port>65535||port==0&&Val("--port",null)!=null)throw new ArgumentException("--port 需要 1..65535");
            h=Host.Resolve(port);
            key=h.Key+Convert.ToBase64String(Encoding.UTF8.GetBytes(selector)).Replace('/','_')+"-";
        }catch(Exception e){
            if(watch||child||final)Note("进程定位失败 "+Describe(e));
            if(child)return 1;
            if(h==null&&e.Message.StartsWith("无法唯一")&&Has("--export-logs")&&Host.Ambiguous()){
                Note("多个 MaaEnd 进程，未触发原生导出；请明确指定 --port");
                return Has("--strict")?1:0;
            }
            return Core(null,watch);
        }
        if(child||watch){
            string dir=SafeRoot(Val("--issue-root",Directory.GetParent(h.Root).FullName),h.Root);
            if(child){
                if(h.Key!=Val("--owner",""))return 1;
                return MonitorLoop.Execute(h,selector,key,dir);
            }
            try{
                using(var ready=new EventWaitHandle(false,EventResetMode.ManualReset,key+"ready"))
                {
                    Spawn(dir,h,selector);
                    if(!ready.WaitOne(6500))Note("监控进程尚未就绪，继续准备调试图像");
                }
            }catch(Exception e){Note("启动监控失败 "+e.Message);}
            return Core(h,true);
        }
        if(final)try{Finish(key);}catch(Exception e){Note("末项通知异常 "+e.Message);}
        return Core(h,false);
    }
    [MTAThread] internal static int Main(string[] argv){
        args=argv;
        try{return Run();}catch(Exception e){Note("运行失败 "+Describe(e));return 1;}
    }
}