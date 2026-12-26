#if TEST
using System;
using System.IO;
using System.Collections.Generic;
using System.Linq;
using System.Drawing;
using System.Diagnostics;
using System.Threading;
using System.Windows.Forms;
using System.Runtime.InteropServices;
class SelfTest {
    [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
    class FixtureForm:Form {
        protected override bool ShowWithoutActivation {get{return true;}}
        public FixtureForm(Color c,int x){
            StartPosition=FormStartPosition.Manual;FormBorderStyle=FormBorderStyle.None;
            ShowInTaskbar=false;Bounds=new Rectangle(x,18,360,230);
            BackColor=c;
            Controls.Add(new Panel{BackColor=Color.White,Left=70,Top=50,Width=65,Height=110});
        }
    }
    static void TestCamera(){
        WindowCamera.SetThreadDpiAwarenessContext(new IntPtr(-4));
        IntPtr fg=GetForegroundWindow();
        int x=Screen.PrimaryScreen.WorkingArea.Right-380;
        using(var target=new FixtureForm(Color.Red,x))
        using(var cover=new FixtureForm(Color.Blue,x)){
            target.Show();cover.Show();cover.Update();target.Update();
            Application.DoEvents();
            int id=Process.GetCurrentProcess().Id;
            var h=target.Handle;
            var t=System.Threading.Tasks.Task.Run(delegate{
                using(var w=new WindowCamera(h,id)){
                    for(int i=0;i<3;i++){
                        using(var b=w.Read()){
                            Console.WriteLine("camera {0} {1} {2}",w.Method,w.Error,b==null?"missing":b.Size.ToString());
                            if(b!=null)Console.WriteLine("Target: {0} {1} {2}",b.GetPixel(190,110),b.GetPixel(100,110),b.GetPixel(260,110));
                            if(b==null||b.GetPixel(260,110).R<200||b.GetPixel(260,110).B>50||b.GetPixel(117,110).G<200)throw new Exception("camera failed");
                        }
                        Thread.Sleep(48);
                    }
                }
            });
            while(!t.IsCompleted){Application.DoEvents();Thread.Sleep(10);}
            t.Wait();
            Console.WriteLine("Foreground unchanged: "+(fg==GetForegroundWindow()));
        }
    }
    static void Assert(bool ok,string name){if(!ok)throw new Exception("FAIL "+name);Console.WriteLine("PASS "+name);}
    static void Replay(string path,string root,string timestamps){
        var times=timestamps.Split(',').Select(t=>DateTime.ParseExact(t,"yyyyMMddHHmmss",System.Globalization.CultureInfo.InvariantCulture)).ToArray();
        if(times.Length!=5)throw new ArgumentException("Provide start and four failure times");
        var watch=Stopwatch.StartNew();
        var cfg=Host.Parse<Config>(File.ReadAllText(Path.Combine(path,"config","mxu-MaaEnd.json")));
        var list=cfg.instances.Single(x=>x.tasks.Count>=24&&x.tasks[7].taskName=="GiftOperator"&&x.tasks[15].taskName=="AutoEssence"&&x.tasks[19].taskName=="AutoEssence"&&x.tasks[23].taskName=="AutoEssence");
        var tr=new Tracker(list);
        var ev=new Evidence(path,root,times[0]);
        var samples=new[]{8,16,20,24};
        var jobs=samples.Select(i=>list.tasks[i-1].id).ToArray();
        var live=new Live{is_running=true,task_run_state=new Run{pending_task_ids=samples.Select(x=>200000000L+x).ToArray(),
            mappings=samples.ToDictionary(i=>(200000000+i).ToString(),i=>list.tasks[i-1].id),
            statuses=new Dictionary<string,string>{{jobs[0],"running"},{"unmapped","failed"}}}};
        Action<TaskRecord> save=f=>{ev.EnsureFolder();ev.Vision(f);ev.Draft(tr.Failed);};
        tr.Poll(live,DateTime.Now,save);
        Assert(tr.Failed.Count==0&&ev.Folder==null,"no output for running and unknown jobs");
        int index=0;
        foreach(string id in jobs){
            var stamp=times[++index];
            live.task_run_state.statuses[id]="failed";
            tr.Poll(live,stamp,save);tr.Poll(live,stamp,save);
        }
        Assert(tr.Failed.Count==4,"deduplication by id");
        live.task_run_state.pending_task_ids=live.task_run_state.pending_task_ids.Concat(new long[]{200000025}).ToArray();
        Assert(tr.Poll(live,DateTime.Now,save),"batch append");
        live.task_run_state.pending_task_ids[0]++;
        Assert(!tr.Poll(live,DateTime.Now,save),"stop on queue change");
        ev.Finish(tr.Failed);Console.WriteLine(ev.Folder+" "+watch.Elapsed);
        foreach(var f in tr.Failed)Console.WriteLine("{0} {1} {2} {3} {4}",f.Prefix,f.Game,f.Node,f.Counts.Reported,f.Reason);
        Assert(tr.Failed.All(f=>f.Log!=null&&f.Game!=null),"four complete logs and game screenshots");
        Assert(tr.Failed.Select(f=>f.Counts.Reported).SequenceEqual(new[]{0,0,6,6}),"round counts");
        Assert(tr.Failed.Select(f=>f.Node).SequenceEqual(new[]{"GiftOperatorMoveFail","AutoEssenceClickEssenceStartButton","AutoEssenceClickDiscardButton","AutoEssenceClickEssenceStartButton"}),"error nodes");
    }
    static void CountTests(){
        var c=new EssenceCounts();
        const string valid=@"PipelineTask node done [result={""completed"":true,""name"":""AutoEssenceChallengeEnter"",""node_id"":1}] [task_id_=100]";
        c.Observe(valid,100); c.Observe(valid,100);
        c.Observe(valid.Replace("true","false").Replace(":1}",":2}"),100);
        c.Observe(valid.Replace(":1}",":3}"),101);
        c.Observe(valid.Replace("PipelineTask node done","Node.Action.Succeeded").Replace(":1}",":4}"),100);
        Assert(c.Entered==1&&!c.Mismatch&&!c.Summary().Contains("进入战斗"),"duplicates, foreign tasks, incomplete evidence");
        c.Verified=true;
        Assert(c.Mismatch&&c.Summary().Contains("未记录结束"),"battle interrupted");
        var dir=Path.Combine(Path.GetTempPath(),"ReporterTests-"+Guid.NewGuid().ToString("N"));
        var app=Path.Combine(dir,"app");var debug=Path.Combine(app,"debug");
        Directory.CreateDirectory(debug);
        try{
            var tr=new Tracker(Host.Parse<ListInfo>(@"{""tasks"":[{""id"":""a"",""taskName"":""AutoEssence""}]}"));
            var live=Host.Parse<Live>(@"{""is_running"":true,""task_run_state"":{""pending_task_ids"":[100],""mappings"":{""100"":""a""},""statuses"":{""a"":""succeeded""}}}");
            var now=new DateTime(2025,1,1,1,0,0);
            tr.Poll(live,now,f=>{throw new Exception("unexpected failure");});
            tr.Poll(live,now,f=>{throw new Exception("unexpected failure");});
            Assert(tr.SucceededEssence.Count==1&&tr.Failed.Count==0,"success tracked separately");
            string prefix=@"[2025-01-01 01:00:00.000][Tasker::run_task] task ";
            string start=prefix+@"start: [cb_detail={""entry"":""AutoEssenceSchedule"",""task_id"":100}]";
            string end=prefix+@"end: [cb_detail={""reason"":""completed"",""task_id"":100}]";
            string finish=valid.Replace("Enter","Finished").Replace(":1}",":2}");
            string ok=valid.Replace("ChallengeEnter","OnSuccess").Replace(":1}",":3}");
            string log=Path.Combine(debug,"maafw.log");
            foreach(int extra in new[]{0,1}){
                var dest=Path.Combine(dir,"test"+extra);
                var ev=new Evidence(app,dest,now);
                var row=new TaskRecord(100,tr.List.tasks[0],1,now);
                File.WriteAllLines(log,new[]{start,valid,finish,ok,extra==1?ok.Replace(":3}",":4}"):"",end});
                ev.Finish(tr.Failed,new List<TaskRecord>{row});
                Assert(row.Counts.Verified&&row.Counts.Reported==1+extra&&row.Counts.Entered==1&&row.Counts.Finished==1,"count nodes for MXU success");
                Assert(ev.Folder==null&&(extra==0?!Directory.Exists(dest):Directory.GetFiles(dest).Length==1&&File.ReadAllText(Directory.GetFiles(dest)[0]).Contains("可能重复计数")),"only warn on mismatch without creating an Issue");
            }
            var first=new TaskRecord(100,tr.List.tasks[0],1,now);
            var second=new TaskRecord(101,tr.List.tasks[0],2,now);
            File.WriteAllLines(log,new[]{start,valid,start.Replace("100","101"),valid.Replace("100","101"),end.Replace("100","101")});
            new Evidence(app,Path.Combine(dir,"gap"),now).Finish(tr.Failed,new List<TaskRecord>{first,second});
            Assert(!first.Counts.Verified&&second.Counts.Verified&&second.Counts.Entered==1,"missing end does not hide later tasks");
            File.WriteAllLines(log,new[]{start,valid});
            var missing=new TaskRecord(100,tr.List.tasks[0],1,now);
            new Evidence(app,Path.Combine(dir,"partial"),now).Finish(tr.Failed,new List<TaskRecord>{missing});
            Assert(!missing.Counts.Verified&&!missing.Counts.Mismatch,"no result on incomplete log");
        }finally{Directory.Delete(dir,true);}
    }
    static void Integration(string dest){
        WindowCamera.SetThreadDpiAwarenessContext(new IntPtr(-4));
        var server=new System.Net.Sockets.TcpListener(System.Net.IPAddress.Loopback,0);
        server.Start();
        int port=((System.Net.IPEndPoint)server.LocalEndpoint).Port;
        Environment.SetEnvironmentVariable("REPORTER_TEST_LISTENER",port+":"+Process.GetCurrentProcess().Id);
        var h=Host.Resolve(port);
        string key=h.Key+Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes("日常")).Replace('/','_')+"-";
        var baseDir=Path.Combine(dest,Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(baseDir);
        int count=0,launched=0;
        var service=new Thread(new ThreadStart(delegate{
            try{
                while(true)using(var socket=server.AcceptTcpClient())
                using(var stream=socket.GetStream())
                using(var reader=new StreamReader(stream)){
                    var request=reader.ReadLine();
                    while(!String.IsNullOrEmpty(reader.ReadLine())){}
                    string json;
                    if(request.Contains("/api/config"))json=@"{""instances"":[{""name"":""日常"",""id"":""list"",""tasks"":[{""id"":""j1"",""taskName"":""Demo""}]}]}";
                    else json=@"{""instances"":{""list"":{""is_running"":true,""task_run_state"":{""pending_task_ids"":[100],""mappings"":{""100"":""j1""},""statuses"":{""j1"":"""+(Interlocked.Increment(ref count)<3||Volatile.Read(ref launched)==0?"running":"failed")+@"""}}}}}";
                    var body=System.Text.Encoding.UTF8.GetBytes(json);
                    var header=System.Text.Encoding.ASCII.GetBytes("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: "+body.Length+"\r\n\r\n");
                    stream.Write(header,0,header.Length);stream.Write(body,0,body.Length);
                }
            }catch(System.Net.Sockets.SocketException){}
        })){IsBackground=true};
        service.Start();
        int x=Screen.PrimaryScreen.WorkingArea.Right-390;
        IntPtr fg=GetForegroundWindow();
        using(var target=new FixtureForm(Color.Red,x))
        using(var cover=new FixtureForm(Color.Blue,x))
        using(var ready=new EventWaitHandle(false,EventResetMode.ManualReset,key+"ready")){
            target.Text="MXU - test window";target.Show();cover.Show();target.Update();cover.Update();Application.DoEvents();
            var t=System.Threading.Tasks.Task.Run(delegate{
                using(var first=Program.Start("MaaEndFailureReporter.exe",new[]{"--prepare-debug","--watch","--instance","日常","--issue-root",baseDir,"--port",port.ToString()})){
                    Assert(first.WaitForExit(10000)&&first.ExitCode==0,"first launcher exits before task failure");
                }
                Assert(ready.WaitOne(0),"watch child ready after launcher exit");
                Volatile.Write(ref launched,1);
                Program.Spawn(baseDir,h,"日常");
                var sw=Stopwatch.StartNew();
                while(count<5&&sw.ElapsedMilliseconds<11000)Thread.Sleep(100);
                Program.Finish(key);
            });
            while(!t.IsCompleted){Application.DoEvents();Thread.Sleep(15);}
            t.Wait();server.Stop();
            Console.WriteLine("Foreground unchanged: "+(fg==GetForegroundWindow()));
        }
        Console.WriteLine(baseDir);
        Assert(count>=5,"local API requests");
        var folder=Directory.GetDirectories(baseDir).Single();
        string md=File.ReadAllText(Path.Combine(folder,"Issue.md"));
        Assert(md.Contains("Demo")&&md.Contains("### 软件画面截图")&&md.Contains("### 游戏画面截图"),"draft headings");
        var files=Directory.GetFiles(folder,"*-MXU-*.png");
        Assert(files.Length>=2&&files.Length<=6,"before/after frames");
        foreach(string file in files)using(var b=new Bitmap(file)){
            Assert(b.GetPixel(260,110).R>200&&b.GetPixel(260,110).B<50,"occluded window pixels");
        }
        Assert(!Directory.GetFiles(folder,"*.zip").Any(),"no false archive for missing logs");
    }
    [STAThread] public static int Main(string[] args){
        try{if(Path.GetFileNameWithoutExtension(Application.ExecutablePath)=="ReporterCore"){
                if(args.SequenceEqual(new[]{"--prepare-debug","--port",Environment.GetEnvironmentVariable("REPORTER_TEST_LISTENER").Split(':')[0]}))return 0;
                return 2;
            }
            if(args[0].StartsWith("--"))return Program.Main(args);
            if(args[0]=="counts")CountTests();else if(args[0]=="integration")Integration(args[1]);else if(args[0]=="camera")TestCamera();else if(args[0]=="replay")Replay(args[1],args[2],args[3]);else throw new ArgumentException(); return 0;}
        catch(Exception ex){Console.WriteLine(ex);return 1;}
    }
}
#endif