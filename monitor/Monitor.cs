using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Threading;

class TaskRecord {
    public string Id,Name,Prefix,Software,Game,Node,Reason,Missing,Options,Log;
    public long Number;
    public int Position;
    public readonly EssenceCounts Counts=new EssenceCounts();
    public bool After;
    public DateTime Seen,Start,End;
    public TaskRecord(long n,Job job,int pos,DateTime now){
        Number=n;Id=job.id;Name=job.taskName??"Unknown";Position=pos;Seen=now;
        Prefix=pos.ToString("00")+"-"+n;
        Options=Summary(job);
    }
    static string Summary(Job job){
        var parts=new List<string>();
        if(job.optionValues!=null)foreach(var kv in job.optionValues){
            var v=kv.Value;if(v==null)continue;
            switch(kv.Key){
            case "AutoEssenceChooseLocation": if(v.caseNames!=null)parts.Add("选择"+String.Join("、",v.caseNames));break;
            case "AutoEssenceObtainMode": parts.Add("领取方式选「"+(v.caseName=="Discard"?"不领取（仅刷素材）":v.caseName)+"」");break;
            case "AutoEssenceRepeatCount":
                if(v.values!=null&&v.values.ContainsKey("AutoEssenceRepeatCountValue"))parts.Add("重复 "+v.values["AutoEssenceRepeatCountValue"]+" 次");break;
            case "OnlyReceiveGift":case "AcceptAllGifts":case "StashBackpackSubTask":
                if(v.value is bool)parts.Add(((bool)v.value?"开启":"关闭")+(kv.Key=="OnlyReceiveGift"?"仅收礼":kv.Key=="AcceptAllGifts"?"收取全部":"整理背包"));break;
            }
        }
        return String.Join("，",parts);
    }
}
class Tracker {
    public ListInfo List;
    public long[] Queue;
    readonly Dictionary<long,string> map=new Dictionary<long,string>();
    readonly HashSet<string> seen=new HashSet<string>();
    public readonly List<TaskRecord> Failed=new List<TaskRecord>();
    public readonly Dictionary<long,TaskRecord> SucceededEssence=new Dictionary<long,TaskRecord>();
    public Tracker(ListInfo list){List=list;}
    public bool Poll(Live st,DateTime now,Action<TaskRecord> notice){
        Run run=st.task_run_state;
        if(run==null||run.statuses==null||run.mappings==null||run.pending_task_ids==null||run.pending_task_ids.Length==0){
            if(st.is_running==false&&Queue!=null)return false;
            throw new InvalidDataException("无当前队列");
        }
        if(Queue==null){
            if(st.is_running!=true)return false;
            Queue=(long[])run.pending_task_ids.Clone();
        }
        // MXU can append batches. A changed prefix or a reset belongs to another run.
        if(!Queue.SequenceEqual(run.pending_task_ids.Take(Queue.Length)))return false;
        if(Queue.Length<run.pending_task_ids.Length)Queue=(long[])run.pending_task_ids.Clone();
        foreach(long n in Queue){
            string id;
            if(!run.mappings.TryGetValue(n.ToString(),out id)||String.IsNullOrEmpty(id))continue;
            if(map.ContainsKey(n)&&map[n]!=id)return false;
            map[n]=id;
        }
        foreach(long n in Queue){
            string id,status;
            if(!map.TryGetValue(n,out id)||!run.statuses.TryGetValue(id,out status)||seen.Contains(id))continue;
            if(status=="succeeded"||status=="success"){
                if(!SucceededEssence.ContainsKey(n)){
                    int index=List.tasks.FindIndex(t=>t.id==id&&t.taskName=="AutoEssence");
                    if(index>=0)SucceededEssence.Add(n,new TaskRecord(n,List.tasks[index],index+1,now));
                }
                continue;
            }
            SucceededEssence.Remove(n);
            if(status!="failed"||!seen.Add(id))continue;
            int pos=List.tasks.FindIndex(t=>t.id==id);
            Job job=pos<0?new Job{id=id,taskName="Unknown"}:List.tasks[pos];
            var f=new TaskRecord(n,job,pos+1,now);Failed.Add(f);notice(f);
        }
        // A rejected submission is marked failed before it can receive a framework ID.
        foreach(var pair in run.statuses){
            if(pair.Value!="failed"||seen.Contains(pair.Key))continue;
            int pos=List.tasks.FindIndex(j=>j.id==pair.Key);
            if(pos<0)continue;
            seen.Add(pair.Key);
            var missing=new TaskRecord(0,List.tasks[pos],pos+1,now);
            Failed.Add(missing);notice(missing);
        }
        return st.is_running!=false;
    }
}
static class MonitorLoop {
    public static int Execute(Host host,string selector,string key,string root){
        bool created;
        using(var mutex=new Mutex(true,key+"worker",out created)){
            if(!created){Program.Note("重复启动，已有监控进程");return 0;}
            using(var ready=new EventWaitHandle(false,EventResetMode.ManualReset,key+"ready"))
            using(var end=new EventWaitHandle(false,EventResetMode.ManualReset,key+"end"))
            using(var done=new EventWaitHandle(false,EventResetMode.ManualReset,key+"done")){
                var camera=new Screens(host);
                var start=DateTime.Now;
                var evidence=new Evidence(host.Root,root,start);
                Tracker tracker=null;
                var pending=new List<TaskRecord>();
                int errors=0;
                try{
                    camera.Start();ready.Set();
                    Program.Note("开始监控 "+host.Pid+" 端口 "+host.Port);
                    var until=DateTime.UtcNow.AddHours(24);
                    while(DateTime.UtcNow<until&&host.Current()){
                        bool exiting=end.WaitOne(0);
                        try{
                            if(tracker==null){
                                Config cfg;
                                try{cfg=host.Fetch<Config>("config");}
                                catch{cfg=Host.Parse<Config>(File.ReadAllText(Path.Combine(host.Root,"config","mxu-MaaEnd.json")));}
                                tracker=new Tracker(cfg.instances.Single(x=>x.id==selector||x.name==selector));
                            }
                            var state=host.Fetch<State>("maa/state");
                            Live live;
                            if(!state.instances.TryGetValue(tracker.List.id,out live))throw new InvalidDataException("未找到运行列表");
                            if(!tracker.Poll(live,DateTime.Now,f=>{
                                evidence.EnsureFolder();
                                pending.Add(f);
                                evidence.TryScreens(camera,f,false);
                                evidence.Vision(f);
                                evidence.Draft(tracker.Failed);
                            }))break;
                            errors=0;
                        }catch(Exception e){
                            if(++errors==1||errors%60==0)Program.Note("监控暂不可用 "+e.Message);
                            if(errors>=150||exiting)break;
                        }
                        foreach(var f in pending.ToArray())if((DateTime.Now-f.Seen).TotalSeconds>=2.1){
                            evidence.TryScreens(camera,f,true);pending.Remove(f);
                        }
                        if(exiting)break;
                        end.WaitOne(errors==0?900:2000);
                    }
                }finally{
                    try{
                        if(pending.Count>0)Thread.Sleep(1700);
                        foreach(var f in pending)evidence.TryScreens(camera,f,true);
                        camera.Stop();
                        if(tracker!=null&&(tracker.Failed.Count>0||tracker.SucceededEssence.Count>0)){
                            if(tracker.Failed.Count>0)evidence.EnsureFolder();
                            evidence.Finish(tracker.Failed,tracker.SucceededEssence.Values.ToList());
                            Program.Note(evidence.Folder==null?"监控结束，无失败材料":"材料生成 "+evidence.Folder);
                        }else Program.Note("监控结束，未观察到已映射的失败任务");
                    }finally{done.Set();}
                }
            }
        }
        return 0;
    }
}