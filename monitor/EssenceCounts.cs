using System;
using System.Collections.Generic;
using System.Text.RegularExpressions;

// Consume a single source of truth. The same event can also be echoed by
// several agents. Only a completed pipeline node in this task counts.
sealed class EssenceCounts {
    static readonly Regex owner=new Regex(@"\[task_id_=(\d+)\]",RegexOptions.Compiled);
    static readonly Regex nodeId=new Regex(@"""node_id""\s*:\s*(\d+)",RegexOptions.Compiled);
    static readonly Regex nodeName=new Regex(@"""name""\s*:\s*""AutoEssence(ChallengeEnter|ChallengeFinished|OnSuccess)""",RegexOptions.Compiled);
    static readonly Regex done=new Regex(@"""completed""\s*:\s*true\b",RegexOptions.Compiled);
    readonly HashSet<string> seen=new HashSet<string>();
    public int Entered,Finished,Reported;
    public bool Verified;
    public bool Mismatch {get{return Verified&&(Entered!=Finished||Finished!=Reported);}}
    public void Observe(string line,long number){
        if(!line.Contains("PipelineTask node done")||!line.Contains("AutoEssence"))return;
        var name=nodeName.Match(line);
        if(!name.Success||!done.IsMatch(line))return;
        var id=owner.Match(line);
        long task;
        if(id.Success&&(!long.TryParse(id.Groups[1].Value,out task)||task!=number))return;
        var key=nodeId.Match(line);
        if(key.Success&&!seen.Add(key.Groups[1].Value))return;
        switch(name.Groups[1].Value){
        case "ChallengeEnter":Entered++;break;
        case "ChallengeFinished":Finished++;break;
        case "OnSuccess":Reported++;break;
        }
    }
    public string Summary(){
        if(!Verified)return "基质计数待核对，缺少完整的同轮任务日志。";
        string s=String.Format("进入战斗 {0} 次，战斗结束 {1} 次，框架报成功 {2} 次。",Entered,Finished,Reported);
        if(!Mismatch)return s;
        s+="计数异常。";
        if(Reported>Finished)s+="成功记录比战斗结束多 "+(Reported-Finished)+" 次，可能重复计数。";
        if(Entered>Finished)s+="存在未记录结束的战斗。";
        if(Finished>Reported)s+="部分战斗结束后未记录成功。";
        if(Finished>Entered)s+="战斗结束记录多于进入记录。";
        return s;
    }
}
